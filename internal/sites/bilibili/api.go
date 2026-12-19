// bilibili 模块的 API 网关。
// 统一注入 Referer、访客指纹 buvid、WBI 签名，并把 B 站业务码映射为分类错误。
package bilibili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	apiBase = "https://api.bilibili.com"
	home    = "https://www.bilibili.com/"
)

// mixinTable 是 WBI 签名的固定置换表，B 站前端 JS 内硬编码。
var mixinTable = [...]int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49,
	33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13, 37, 48, 7, 16, 24, 55, 40,
	61, 26, 17, 0, 1, 60, 51, 30, 4, 22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11,
	36, 20, 34, 44, 52,
}

// 业务码 → 分类。未列出的非零码按 ErrChanged 处理并带出原文。
var codeMap = map[int64]media.Code{
	-404:    media.ErrNotFound,      // 啥都木有
	62002:   media.ErrNotFound,      // 稿件不可见
	62004:   media.ErrNotFound,      // 稿件审核中
	-101:    media.ErrLoginRequired, // 账号未登录
	-403:    media.ErrLoginRequired, // 访问权限不足
	62012:   media.ErrLoginRequired, // 仅 UP 主自己可见
	87008:   media.ErrLoginRequired, // 充电专属
	-352:    media.ErrRateLimited,   // 风控校验失败
	-412:    media.ErrRateLimited,   // 请求被拦截
	-10403:  media.ErrGeoBlocked,    // 地区限制
	6002003: media.ErrGeoBlocked,    // 番剧地区限制
}

type api struct {
	http     *httpx.Client
	mixinKey string
}

func newAPI(ctx context.Context, c *httpx.Client) *api {
	a := &api{http: c}
	a.ensureVisitor(ctx)
	return a
}

func (a *api) header() map[string]string {
	return map[string]string{"Referer": home, "Origin": strings.TrimSuffix(home, "/")}
}

// get 请求 B 站 API 并返回 data（PGC 接口为 result）。
func (a *api) get(ctx context.Context, endpoint string, q url.Values) (any, error) {
	var resp any
	if err := a.http.JSON(ctx, httpx.Req{URL: apiBase + endpoint + "?" + q.Encode(), Header: a.header()}, &resp); err != nil {
		if se, ok := errors.AsType[*httpx.StatusError](err); ok && se.Status == 412 {
			return nil, media.Errorf(media.ErrRateLimited, site, "Bilibili is limiting this network: wait a little, or pass --cookies")
		}
		return nil, err
	}
	if code := scrape.Int(resp, "code"); code != 0 {
		msg := scrape.Str(resp, "message")
		kind, ok := codeMap[code]
		if !ok {
			kind = media.ErrChanged
		}
		return nil, media.Errorf(kind, site, "Bilibili answered %d: %s", code, msg)
	}
	if r := scrape.Get(resp, "result"); r != nil {
		return r, nil
	}
	return scrape.Get(resp, "data"), nil
}

// signed 以 WBI 签名请求。签名密钥在每个 api 实例首次签名时加载。
func (a *api) signed(ctx context.Context, endpoint string, q url.Values) (any, error) {
	if a.mixinKey == "" {
		if err := a.loadKeys(ctx); err != nil {
			return nil, err
		}
	}
	return a.get(ctx, endpoint, wbiSign(q, a.mixinKey, time.Now()))
}

// loadKeys 从 nav 接口读取 img_key 与 sub_key。未登录时 nav 返回 -101，但 wbi_img 依然存在。
func (a *api) loadKeys(ctx context.Context) error {
	var resp any
	if err := a.http.JSON(ctx, httpx.Req{URL: apiBase + "/x/web-interface/nav", Header: a.header()}, &resp); err != nil {
		return err
	}
	img := stem(scrape.Str(resp, "data", "wbi_img", "img_url"))
	sub := stem(scrape.Str(resp, "data", "wbi_img", "sub_url"))
	if img == "" || sub == "" {
		return media.Errorf(media.ErrChanged, site, "Bilibili didn't give the signing keys")
	}
	a.mixinKey = mixinKey(img + sub)
	return nil
}

// ensureVisitor 写入 buvid3/buvid4 访客指纹；缺失时多数接口返回 -352 风控。
func (a *api) ensureVisitor(ctx context.Context) {
	if a.http.Cookie(home, "buvid3") != "" {
		return
	}
	var resp any
	if err := a.http.JSON(ctx, httpx.Req{URL: apiBase + "/x/frontend/finger/spi", Header: a.header()}, &resp); err != nil {
		return
	}
	for name, key := range map[string]string{"buvid3": "b_3", "buvid4": "b_4"} {
		if v := scrape.Str(resp, "data", key); v != "" {
			a.http.SetCookie(home, name, v)
			a.http.SetCookie(apiBase, name, v)
		}
	}
}

func mixinKey(raw string) string {
	var b strings.Builder
	for _, i := range mixinTable {
		if i < len(raw) {
			b.WriteByte(raw[i])
		}
	}
	s := b.String()
	return s[:min(32, len(s))]
}

// wbiSign 追加 wts 与 w_rid：参数按键排序，值剔除 !'()*，以 %20 编码空格，再拼接密钥取 MD5。
func wbiSign(q url.Values, key string, now time.Time) url.Values {
	out := url.Values{}
	for k, vs := range q {
		for _, v := range vs {
			out.Add(k, strings.Map(func(r rune) rune {
				if strings.ContainsRune("!'()*", r) {
					return -1
				}
				return r
			}, v))
		}
	}
	out.Set("wts", strconv.FormatInt(now.Unix(), 10))
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, escape(k)+"="+escape(out.Get(k)))
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + key))
	out.Set("w_rid", hex.EncodeToString(sum[:]))
	return out
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func stem(u string) string {
	base := path.Base(u)
	return strings.TrimSuffix(base, path.Ext(base))
}
