// httpx 模块的唯一 HTTP 出口。
// 提取器与下载器共享同一 Client，从而共享 Cookie 罐。
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
)

// DesktopUA 是默认桌面浏览器 UA。站点需要其他 UA 时在 Req.Header 中覆盖。
const DesktopUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

const (
	defaultTimeout = 30 * time.Second
	maxAttempts    = 3
	retryBase      = 500 * time.Millisecond
	maxErrorBody   = 512
)

type Options struct {
	CookieFile string         // Netscape 格式 Cookie 文件，空则不加载
	Cookies    []*http.Cookie // 额外 Cookie（如读自浏览器）；Domain 以点开头为域 Cookie
	Proxy      string         // http(s):// 或 socks5:// 代理
	Timeout    time.Duration  // 单次请求头超时；下载正文不受此限
	Log        *slog.Logger   // 非空时以 Debug 级记录每次请求
}

type Client struct {
	hc   *http.Client
	anon *http.Client // 与 hc 共用连接，没有 Cookie 罐
	jar  *cookiejar.Jar
	log  *slog.Logger
}

func New(o Options) (*Client, error) {
	jar, _ := cookiejar.New(nil)
	if o.CookieFile != "" {
		if err := loadNetscape(jar, o.CookieFile); err != nil {
			return nil, fmt.Errorf("reading cookies: %w", err)
		}
	}
	fill(jar, o.Cookies)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = orDefault(o.Timeout, defaultTimeout)
	tr.MaxIdleConnsPerHost = 16
	if o.Proxy != "" {
		p, err := url.Parse(o.Proxy)
		if err != nil {
			return nil, fmt.Errorf("proxy: %w", err)
		}
		tr.Proxy = http.ProxyURL(p)
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Client{hc: &http.Client{Transport: tr, Jar: jar}, anon: &http.Client{Transport: tr}, jar: jar, log: log}, nil
}

// Req 描述一次请求。JSON 非空时序列化为请求体并设置 Content-Type。
type Req struct {
	Method string
	URL    string
	Header map[string]string
	Body   []byte
	JSON   any
	// Anonymous 为真时不带也不保存 Cookie，用于与登录态冲突的访客接口。
	Anonymous bool
}

// StatusError 表示站点以非 2xx 状态应答。
type StatusError struct {
	URL    string
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d from %s", e.Status, hostOf(e.URL))
}

// statusCodes 把语义明确的 4xx 映射为分类；403 等含义随站点而变的状态不分类，由站点自行映射。
var statusCodes = map[int]media.Code{
	401: media.ErrLoginRequired,
	404: media.ErrNotFound,
	410: media.ErrNotFound,
	429: media.ErrRateLimited,
	451: media.ErrGeoBlocked,
}

// classify 为可分类的 4xx 包上 media.Error；*StatusError 仍留在错误链上供站点判别。
func classify(e *StatusError) error {
	if code, ok := statusCodes[e.Status]; ok {
		return media.Wrap(code, "", e, "request refused")
	}
	return e
}

// Send 发出请求并在非 2xx 时返回 *StatusError（可分类时外包 media.Error）。调用方负责关闭 Body。
// 超时、连接中断与 5xx 按指数退避重试，耗尽后报 network；请求体可重放，故 POST 同样重试。
func (c *Client) Send(ctx context.Context, r Req) (*http.Response, error) {
	body := r.Body
	if r.JSON != nil {
		b, err := json.Marshal(r.JSON)
		if err != nil {
			return nil, err
		}
		body = b
	}
	method := orDefault(r.Method, http.MethodGet)
	if body != nil && r.Method == "" {
		method = http.MethodPost
	}
	hc := c.hc
	if r.Anonymous {
		hc = c.anon
	}
	var last error
	for attempt := range maxAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryBase << (attempt - 1)):
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, r.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", DesktopUA)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		if r.JSON != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range r.Header {
			req.Header.Set(k, v)
		}
		resp, err := hc.Do(req)
		c.log.Debug("http", "method", method, "url", trimURL(r.URL), "range", req.Header.Get("Range"), "status", statusOf(resp), "err", err)
		if err != nil {
			last = withoutURL(err)
			if ctx.Err() != nil || !retryable(err) {
				break
			}
			continue
		}
		if resp.StatusCode < 400 {
			return resp, nil
		}
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
		se := &StatusError{URL: r.URL, Status: resp.StatusCode, Body: string(snippet)}
		if resp.StatusCode < 500 {
			return nil, classify(se)
		}
		last = se
	}
	return nil, media.Wrap(media.ErrNetwork, "", last, "request to "+hostOf(r.URL)+" failed")
}

// Text 返回响应正文。
func (c *Client) Text(ctx context.Context, r Req) (string, error) {
	resp, err := c.Send(ctx, r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// JSON 将响应正文解码进 out。
func (c *Client) JSON(ctx context.Context, r Req, out any) error {
	resp, err := c.Send(ctx, r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding %s: %w", hostOf(r.URL), err)
	}
	return nil
}

// Expand 跟随重定向并返回最终 URL，用于短链展开。
func (c *Client) Expand(ctx context.Context, r Req) (string, error) {
	resp, err := c.Send(ctx, r)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	return resp.Request.URL.String(), nil
}

// Cookie 返回 Cookie 罐中发往 rawURL 的指定 Cookie 值。
func (c *Client) Cookie(rawURL, name string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	for _, ck := range c.jar.Cookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

// SetCookie 向 Cookie 罐写入一个 Cookie，作用于 rawURL 的主域。
func (c *Client) SetCookie(rawURL, name, value string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	c.jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/", Domain: u.Hostname()}})
}

// withoutURL 去掉 net/http 附在错误上的完整地址：流地址带签名和出口 IP，不该出现在报错里。
func withoutURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err
	}
	return err
}

// retryable 认定超时与连接中断为暂时故障。io.EOF 是对方在应答之前就断开了连接。
func retryable(err error) bool {
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "connection reset")
}

func statusOf(r *http.Response) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}

func trimURL(s string) string {
	const keep = 160
	if len(s) > keep {
		return s[:keep] + "…"
	}
	return s
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

func orDefault[T comparable](v, fallback T) T {
	var zero T
	if v == zero {
		return fallback
	}
	return v
}
