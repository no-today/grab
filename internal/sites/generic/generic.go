// generic 模块，注册表的最后一道。
// 直链按 Content-Type 成流；HTML 页静态嗅探 meta、媒体标签、JSON-LD、裸链接，iframe 交还注册表。
package generic

import (
	"context"
	"io"
	"mime"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	site        = "Generic"
	maxPageSize = 8 << 20
	maxEmbeds   = 3
)

var (
	ldRe      = regexp.MustCompile(`(?is)<script[^>]+application/ld\+json[^>]*>(.*?)</script>`)
	bareURLRe = regexp.MustCompile(`https?:(?:\\?/){2}[^"'\s<>()]+?\.(?:m3u8|mpd|mp4|m4v|webm|mov|m4a|mp3|ogg)(?:\?[^"'\s<>()\\]*)?`)
	metaKeys  = []string{"og:video:secure_url", "og:video:url", "og:video", "twitter:player:stream"}
	videoExts = []string{".mp4", ".m4v", ".webm", ".mov", ".mkv", ".flv"}
	audioExts = []string{".mp3", ".m4a", ".ogg", ".oga", ".opus", ".flac", ".wav"}
)

// Extractor 是兜底解析器，由 sites/all 装配在全部站点之后。
var Extractor extractor.Extractor = generic{}

type generic struct{}

func (generic) Name() string { return site }

func (generic) Match(*url.URL) bool { return true }

func (generic) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	resp, err := env.HTTP.Send(ctx, httpx.Req{URL: u.String(), Header: map[string]string{"Accept": "*/*"}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	final := resp.Request.URL
	ctype, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if proto, kind, ok := classify(final.Path, ctype); ok {
		return direct(final, proto, kind, resp.ContentLength), nil
	}
	if !strings.Contains(ctype, "html") && ctype != "" {
		return nil, media.Errorf(media.ErrUnsupported, site, "%s is neither a page nor media", ctype)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
	if err != nil {
		return nil, err
	}
	return fromPage(ctx, env, final, string(body))
}

func fromPage(ctx context.Context, env *extractor.Env, base *url.URL, page string) (*media.Media, error) {
	m := &media.Media{
		Site:      site,
		ID:        path.Base(strings.TrimSuffix(base.Path, "/")),
		Title:     scrape.Title(page),
		PageURL:   base.String(),
		Thumbnail: scrape.Resolve(base, scrape.Meta(page, "og:image")),
		Headers:   map[string]string{"Referer": base.String()},
	}
	if m.ID == "" || m.ID == "." {
		m.ID = base.Hostname()
	}
	var embeds []string
	add := func(raw string) {
		u := scrape.Resolve(base, strings.ReplaceAll(raw, `\/`, "/"))
		if u == "" {
			return
		}
		if pu, err := url.Parse(u); err == nil {
			if proto, kind, ok := classify(pu.Path, ""); ok {
				addFormat(m, u, proto, kind)
				return
			}
		}
		embeds = append(embeds, u)
	}
	for _, k := range metaKeys {
		if v := scrape.Meta(page, k); v != "" {
			add(v)
		}
	}
	for _, tag := range scrape.Tags(page, "video", "audio", "source") {
		a := scrape.Attrs(tag)
		add(first(a["src"], a["data-src"]))
	}
	for _, ld := range ldRe.FindAllStringSubmatch(page, -1) {
		if v, err := scrape.Decode(ld[1]); err == nil {
			walkLD(v, add)
		}
	}
	for _, raw := range bareURLRe.FindAllString(page, -1) {
		add(raw)
	}
	if len(m.Formats) > 0 {
		m.Formats = enrichHLS(ctx, env, m)
		return m, nil
	}
	for _, tag := range scrape.Tags(page, "iframe") {
		add(scrape.Attrs(tag)["src"])
	}
	// 页面本身不含媒体时，交还注册表解析嵌入的站点播放器。
	for i, e := range dedupe(embeds) {
		if i >= maxEmbeds {
			break
		}
		if sub, err := env.Resolve(ctx, e); err == nil && sub.Site != site {
			return sub, nil
		}
	}
	return nil, media.Errorf(media.ErrNotFound, site,
		"no video or audio found in the page HTML: the site may load media dynamically with JavaScript")
}

// walkLD 递归收集 JSON-LD 中任意对象的 contentUrl 与 embedUrl，不看 @type。
func walkLD(v any, add func(string)) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			walkLD(e, add)
		}
	case map[string]any:
		for _, k := range []string{"contentUrl", "embedUrl"} {
			if s, ok := x[k].(string); ok {
				add(s)
			}
		}
		for _, e := range x {
			walkLD(e, add)
		}
	}
}

func classify(p, ctype string) (media.Protocol, media.Kind, bool) {
	ext := strings.ToLower(path.Ext(p))
	switch {
	case ext == ".m3u8" || strings.Contains(ctype, "mpegurl"):
		return media.HLS, media.AV, true
	case ext == ".mpd" || strings.Contains(ctype, "dash+xml"):
		return media.DASH, media.AV, true
	case strings.HasPrefix(ctype, "video/") || slices.Contains(videoExts, ext):
		return media.HTTPS, media.AV, true
	case strings.HasPrefix(ctype, "audio/") || slices.Contains(audioExts, ext):
		return media.HTTPS, media.Audio, true
	}
	return "", 0, false
}

func direct(u *url.URL, proto media.Protocol, kind media.Kind, size int64) *media.Media {
	name := path.Base(u.Path)
	m := &media.Media{
		Site:    site,
		ID:      strings.TrimSuffix(name, path.Ext(name)),
		Title:   strings.TrimSuffix(name, path.Ext(name)),
		PageURL: u.String(),
	}
	addFormat(m, u.String(), proto, kind)
	if size > 0 && proto == media.HTTPS {
		m.Formats[0].Size = size
	}
	return m
}

func addFormat(m *media.Media, u string, proto media.Protocol, kind media.Kind) {
	for _, f := range m.Formats {
		if f.URL == u {
			return
		}
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.SplitN(u, "?", 2)[0])), ".")
	if proto != media.HTTPS || ext == "" {
		ext = "mp4"
	}
	m.Formats = append(m.Formats, media.Format{
		ID: string(proto) + "-" + strconv.Itoa(len(m.Formats)), Kind: kind, Protocol: proto, URL: u, Ext: ext,
	})
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

var (
	attrRe = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)
	resRe  = regexp.MustCompile(`^(\d+)x(\d+)$`)
)

// enrichHLS 读取各 m3u8 清单，把 RESOLUTION、BANDWIDTH、FRAME-RATE、CODECS 写入格式。
// 主清单含多档时展开为每档一条；读取失败的格式原样保留。
func enrichHLS(ctx context.Context, env *extractor.Env, m *media.Media) []media.Format {
	var out []media.Format
	for _, f := range m.Formats {
		if f.Protocol != media.HLS {
			out = append(out, f)
			continue
		}
		vs := variants(ctx, env, f.URL, m.Headers)
		switch len(vs) {
		case 0:
			out = append(out, f)
		case 1:
			v := vs[0]
			v.ID, v.URL = f.ID, f.URL // 保留主清单地址，下载时由 ffmpeg 选流
			out = append(out, v)
		default:
			for i, v := range vs {
				v.ID = f.ID + "-" + strconv.Itoa(i)
				out = append(out, v)
			}
		}
	}
	return out
}

func variants(ctx context.Context, env *extractor.Env, raw string, hdr map[string]string) []media.Format {
	base, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	h := map[string]string{"Accept": "*/*"}
	for k, v := range hdr {
		h[k] = v
	}
	resp, err := env.HTTP.Send(ctx, httpx.Req{URL: raw, Header: h})
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	var out []media.Format
	lines := strings.Split(string(body), "\n")
	for i, ln := range lines {
		ln = strings.TrimSpace(ln)
		rest, ok := strings.CutPrefix(ln, "#EXT-X-STREAM-INF:")
		if !ok {
			continue
		}
		f := media.Format{Kind: media.AV, Protocol: media.HLS, Ext: "mp4"}
		for _, a := range attrRe.FindAllStringSubmatch(rest, -1) {
			v := strings.Trim(a[2], `"`)
			switch a[1] {
			case "RESOLUTION":
				if r := resRe.FindStringSubmatch(v); r != nil {
					f.Width, _ = strconv.Atoi(r[1])
					f.Height, _ = strconv.Atoi(r[2])
				}
			case "BANDWIDTH":
				if f.Bitrate == 0 {
					f.Bitrate, _ = strconv.Atoi(v)
				}
			case "AVERAGE-BANDWIDTH":
				f.Bitrate, _ = strconv.Atoi(v)
			case "FRAME-RATE":
				f.FPS, _ = strconv.ParseFloat(v, 64)
			case "CODECS":
				for _, c := range strings.Split(v, ",") {
					c = strings.TrimSpace(c)
					if strings.HasPrefix(c, "mp4a") {
						f.ACodec = c
					} else if c != "" {
						f.VCodec = c
					}
				}
			}
		}
		for _, nx := range lines[i+1:] {
			nx = strings.TrimSpace(nx)
			if nx == "" || strings.HasPrefix(nx, "#") {
				continue
			}
			f.URL = scrape.Resolve(base, nx)
			break
		}
		if f.URL != "" {
			out = append(out, f)
		}
	}
	return out
}
