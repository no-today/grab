// extractor 模块的路由中枢。
// 按给定顺序匹配站点解析器，未命中时交给兜底解析器；解析器失效时转给后备工具。站点清单由 sites/all 显式给出。
package extractor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

// maxDepth 限制 Resolve 递归深度，阻断 iframe 互相嵌套的环。
const maxDepth = 3

type depthKey struct{}

type Registry struct {
	sites    []Extractor
	fallback Extractor
}

// NewRegistry 按 sites 的顺序路由，全部不匹配时交给 fallback（可为 nil）。
func NewRegistry(sites []Extractor, fallback Extractor) *Registry {
	return &Registry{sites: sites, fallback: fallback}
}

// Find 返回第一个匹配 u 的站点解析器；无匹配时返回兜底（可能为 nil）。
func (r *Registry) Find(u *url.URL) Extractor {
	for _, s := range r.sites {
		if s.Match(u) {
			return s
		}
	}
	return r.fallback
}

// Extract 解析 rawURL。env.Resolve 被替换为指向本注册表的递归入口。
func (r *Registry) Extract(ctx context.Context, env Env, rawURL string) (*media.Media, error) {
	depth, _ := ctx.Value(depthKey{}).(int)
	if depth >= maxDepth {
		return nil, media.Errorf(media.ErrUnsupported, "", "embedding is nested too deep at %s", rawURL)
	}
	u, err := ParseURL(rawURL)
	if err != nil {
		return nil, err
	}
	x := r.Find(u)
	if x == nil {
		return nil, media.Errorf(media.ErrUnsupported, "", "no extractor for %s", u.Host)
	}
	ctx = context.WithValue(ctx, depthKey{}, depth+1)
	env.Resolve = func(ctx context.Context, raw string) (*media.Media, error) {
		return r.Extract(ctx, env, raw)
	}
	m, err := x.Extract(ctx, &env, u)
	if err != nil && depth == 0 && env.Backup != nil && ctx.Err() == nil && r.backupHelps(x, err) {
		var berr error
		if m, berr = r.Backup(ctx, env, rawURL); berr == nil {
			return m, nil
		}
		// 保留自研解析器的分类；后备也不认识这个网址时，它的说法没有新信息。
		if media.CodeOf(berr) != media.ErrUnsupported {
			err = fmt.Errorf("%w (%s also failed: %v)", err, env.Backup.Name(), berr)
		}
	}
	if err != nil {
		return nil, err
	}
	if m.Site == "" {
		m.Site = x.Name()
	}
	if m.PageURL == "" {
		m.PageURL = u.String()
	}
	return m, nil
}

// backupHelps 判断换后备工具是否可能成功：解析器失效、缺运行时或原因不明时值得一试；
// 内容不存在、要登录、限流、地区限制和断网，换工具结果也一样。
func (r *Registry) backupHelps(x Extractor, err error) bool {
	switch media.CodeOf(err) {
	case media.ErrChanged, media.ErrNeedsRuntime, media.ErrUnsupported, "":
		return true
	case media.ErrNotFound:
		// 兜底嗅探的 not_found 多指网页里没找到视频，但 HTTP 404 是网页本身不存在。
		_, gone := errors.AsType[*httpx.StatusError](err)
		return x == r.fallback && !gone
	}
	return false
}

// Backup 直接用后备工具解析 rawURL，供流地址反复被拒时换一条路取地址。没有后备时返回 needs_runtime。
func (r *Registry) Backup(ctx context.Context, env Env, rawURL string) (*media.Media, error) {
	if env.Backup == nil {
		return nil, media.Errorf(media.ErrNeedsRuntime, "", "no backup extractor")
	}
	u, err := ParseURL(rawURL)
	if err != nil {
		return nil, err
	}
	m, err := env.Backup.Extract(ctx, u.String(), env.Limit)
	if err != nil {
		return nil, err
	}
	m.Via = env.Backup.Name()
	// 已支持的站点沿用自己的名字：缓存目录与断点都以站点名和 ID 识别同一视频。
	if x := r.Find(u); x != nil && x != r.fallback {
		m.Site = x.Name()
	}
	if m.PageURL == "" {
		m.PageURL = u.String()
	}
	return m, nil
}

// shellEscape 匹配 shell 转义的标点。zsh 粘贴链接时自动写成 watch\?v\=，放进引号后反斜杠会原样传入。
var shellEscape = regexp.MustCompile(`\\([!-/:-@\[\]^_{|}~])`)

// ParseURL 接受缺省协议的输入，还原 shell 转义的标点，并统一小写主机名。
func ParseURL(raw string) (*url.URL, error) {
	input := strings.TrimSpace(raw)
	raw = shellEscape.ReplaceAllString(input, "$1")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !webHost(u.Hostname()) || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, media.Errorf(media.ErrUnsupported, "", "%q is not a web address", input)
	}
	u.Host = strings.ToLower(u.Host)
	return u, nil
}

// webHost 判断主机名像网址：含点的域名、localhost 或 IP；拦下「@karpathy」这类误把账号当网址的输入。
func webHost(h string) bool {
	return strings.Contains(h, ".") || h == "localhost" || net.ParseIP(h) != nil
}

// HostIs 判断 u 的主机名是否为 domain 或其子域。
func HostIs(u *url.URL, domains ...string) bool {
	h := u.Hostname()
	for _, d := range domains {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// Describe 返回站点名清单，供命令行帮助展示。
func (r *Registry) Describe() []string {
	out := make([]string, 0, len(r.sites)+1)
	for _, s := range r.sites {
		out = append(out, s.Name())
	}
	if r.fallback != nil {
		out = append(out, r.fallback.Name())
	}
	return out
}
