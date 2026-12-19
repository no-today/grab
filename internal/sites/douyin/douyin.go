// douyin 模块入口。
// 取数两级降级：分享页 SSR 数据 → 浏览器层页面上下文 fetch（由页面风控 SDK 自动签名）。
// 分享页目前只渲染外壳、不带作品数据，实际由浏览器层取数。
package douyin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	site     = "Douyin"
	shareURL = "https://www.iesdouyin.com/share/video/"
	mobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
)

var idRe = regexp.MustCompile(`/(?:video|note|slides|share/(?:video|note|slides))/(\d{8,})`)

// pageScript 在 douyin.com 页面内请求详情接口；页面风控 SDK 劫持 fetch 并补上 a_bogus 等签名。
const pageScript = `const id = %q;
let why = "";
for (let i = 0; i < 12; i++) {
  try {
    const res = await fetch("/aweme/v1/web/aweme/detail/?aweme_id=" + id +
      "&device_platform=webapp&aid=6383&version_code=190500&version_name=19.5.0&platform=PC&cookie_enabled=true",
      {credentials: "include", headers: {"Accept": "application/json, text/plain, */*"}});
    const text = await res.text();
    if (res.ok && text) {
      const data = JSON.parse(text);
      if (data.aweme_detail) return JSON.stringify({ok: true, item: data.aweme_detail});
      // filter_detail 是确定的拒绝（作品不存在、作者失效等），不必重试。
      const f = data.filter_detail;
      if (f) return JSON.stringify({ok: false, why: f.detail_msg || f.filter_reason});
      why = data.status_msg || ("code " + data.status_code);
    } else {
      why = "HTTP " + res.status;
    }
  } catch (e) { why = String(e); }
  await new Promise(r => setTimeout(r, 300));
}
return JSON.stringify({ok: false, why});`

// Extractor 是本站点的解析器，由 sites/all 装配。
var Extractor extractor.Extractor = douyin{}

type douyin struct{}

func (douyin) Name() string { return site }

func (douyin) Match(u *url.URL) bool {
	if extractor.HostIs(u, "v.douyin.com") {
		return true
	}
	return extractor.HostIs(u, "douyin.com", "iesdouyin.com") && awemeID(u) != ""
}

func awemeID(u *url.URL) string {
	if m := idRe.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	for _, k := range []string{"modal_id", "vid"} {
		if v := u.Query().Get(k); v != "" {
			return v
		}
	}
	return ""
}

func (douyin) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	if extractor.HostIs(u, "v.douyin.com") {
		full, err := env.HTTP.Expand(ctx, httpx.Req{URL: u.String(), Header: map[string]string{"User-Agent": mobileUA}})
		if err != nil {
			return nil, err
		}
		return env.Resolve(ctx, full)
	}
	id := awemeID(u)
	a, err := fromShare(ctx, env.HTTP, id)
	if err == nil {
		return fromAweme(a)
	}
	if media.CodeOf(err) != media.ErrChanged {
		return nil, err // 网络错误等原样上报；只有分享页无数据才值得换浏览器层
	}
	if env.Page == nil {
		return nil, media.Errorf(media.ErrNeedsRuntime, site,
			"Douyin serves video data only to a real browser page, and the browser layer needs macOS")
	}
	return fromPage(ctx, env.Page, id)
}

// fromShare 读取移动端分享页内嵌的 window._ROUTER_DATA。
func fromShare(ctx context.Context, c *httpx.Client, id string) (any, error) {
	page, err := c.Text(ctx, httpx.Req{URL: shareURL + id + "/", Header: map[string]string{"User-Agent": mobileUA}})
	if err != nil {
		return nil, err
	}
	data, ok := scrape.JSONAfter(page, "window._ROUTER_DATA")
	if !ok {
		return nil, media.Errorf(media.ErrChanged, site, "the share page has no data")
	}
	loaders, _ := scrape.Get(data, "loaderData").(map[string]any)
	for _, v := range loaders {
		if item := scrape.Get(v, "videoInfoRes", "item_list", 0); item != nil {
			return item, nil
		}
	}
	// 分享页不带作品时分不清是已删除还是改版，交给浏览器层判定。
	return nil, media.Errorf(media.ErrChanged, site, "the share page lists no video")
}

func fromPage(ctx context.Context, p extractor.PageRunner, id string) (*media.Media, error) {
	out, err := p.Run(ctx, "https://www.douyin.com/video/"+id, fmt.Sprintf(pageScript, id))
	if err != nil {
		return nil, err
	}
	var res struct {
		OK   bool            `json:"ok"`
		Item json.RawMessage `json:"item"`
		Why  string          `json:"why"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return nil, media.Wrap(media.ErrChanged, site, err, "the page script gave no JSON")
	}
	if !res.OK {
		return nil, media.Errorf(media.ErrNotFound, site, "Douyin didn't show this video: %s", res.Why)
	}
	item, err := scrape.Decode(string(res.Item))
	if err != nil {
		return nil, err
	}
	return fromAweme(item)
}
