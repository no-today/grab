// tiktok 模块入口。
// 读取视频页 __UNIVERSAL_DATA_FOR_REHYDRATION__；遇 WAF 挑战求解后重取，最多 3 轮；被重定向到状态页时按状态分类报错。
package tiktok

import (
	"context"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	site       = "TikTok"
	dataMarker = `id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">`
)

var idRe = regexp.MustCompile(`/(?:video|photo)/(\d+)`)

// Extractor 是本站点的解析器，由 sites/all 装配。
var Extractor extractor.Extractor = tiktok{}

type tiktok struct{}

func (tiktok) Name() string { return site }

func (tiktok) Match(u *url.URL) bool {
	if extractor.HostIs(u, "vm.tiktok.com", "vt.tiktok.com") {
		return true
	}
	return extractor.HostIs(u, "tiktok.com") && idRe.MatchString(u.Path)
}

func (tiktok) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	if extractor.HostIs(u, "vm.tiktok.com", "vt.tiktok.com") {
		full, err := env.HTTP.Expand(ctx, httpx.Req{URL: u.String()})
		if err != nil {
			return nil, err
		}
		return env.Resolve(ctx, full)
	}
	id := idRe.FindStringSubmatch(u.Path)[1]
	pageURL := "https://www.tiktok.com/@/video/" + id
	page, err := fetchPage(ctx, env.HTTP, pageURL)
	if err != nil {
		return nil, err
	}
	data, ok := scrape.JSONAfter(page, dataMarker)
	if !ok {
		return nil, media.Errorf(media.ErrRateLimited, site, "TikTok didn't show the video: it may need --cookies, or another network")
	}
	detail := scrape.Get(data, "__DEFAULT_SCOPE__", "webapp.video-detail")
	if code := scrape.Int(detail, "statusCode"); code != 0 {
		return nil, media.Errorf(media.ErrNotFound, site, "TikTok answered %d: %s", code, scrape.Str(detail, "statusMsg"))
	}
	item := scrape.Get(detail, "itemInfo", "itemStruct")
	if item == nil {
		return nil, media.Errorf(media.ErrChanged, site, "the page has no video data")
	}
	return fromItem(item)
}

// wafRounds 限定连续求解 WAF 挑战的轮数：放行 Cookie 有时只管一次请求，重取又遇新挑战。
const wafRounds = 3

// fetchPage 取视频页；遇 WAF 挑战时写入放行 Cookie 后重取；被重定向到状态页时按状态报错。
func fetchPage(ctx context.Context, c *httpx.Client, pageURL string) (string, error) {
	h := map[string]string{"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"}
	for round := 0; ; round++ {
		resp, err := c.Send(ctx, httpx.Req{URL: pageURL, Header: h})
		if err != nil {
			return "", err
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return "", err
		}
		if err := statusPage(resp.Request.URL); err != nil {
			return "", err
		}
		page := string(b)
		if strings.Contains(page, dataMarker) || round == wafRounds {
			return page, nil
		}
		name, value, werr := solveWAF(page)
		if werr != nil {
			return page, nil
		}
		c.SetCookie("https://www.tiktok.com/", name, value)
	}
}

// statusPage 识别 TikTok 把请求重定向到的 /status?status=N 页面；status=7 即本地区不可用。
func statusPage(u *url.URL) error {
	if u.Path != "/status" {
		return nil
	}
	s := u.Query().Get("status")
	if s == "7" {
		return media.Errorf(media.ErrGeoBlocked, site, "TikTok isn't available in this network's region: try --proxy in another region")
	}
	return media.Errorf(media.ErrRateLimited, site, "TikTok sent a status page (status %s) instead of the video", s)
}

func fromItem(item any) (*media.Media, error) {
	id := scrape.Str(item, "id")
	author := scrape.Str(item, "author", "uniqueId")
	v := scrape.Get(item, "video")
	m := &media.Media{
		Site:      site,
		ID:        id,
		Title:     strings.TrimSpace(scrape.Str(item, "desc")),
		Author:    author,
		PageURL:   "https://www.tiktok.com/@" + author + "/video/" + id,
		Thumbnail: scrape.Str(v, "cover"),
		Duration:  media.Seconds(time.Duration(scrape.Int(v, "duration")) * time.Second),
		Published: scrape.Unix(item, "createTime"),
		// 视频 CDN 校验 Referer 与页面下发的 tt_chain_token Cookie；Cookie 由共享罐自动携带。
		Headers: map[string]string{"Referer": "https://www.tiktok.com/"},
	}
	if imgs := scrape.List(item, "imagePost", "images"); len(imgs) > 0 {
		for _, img := range imgs {
			if u := scrape.Str(img, "imageURL", "urlList", 0); u != "" {
				m.Images = append(m.Images, media.Image{
					URL: u, Width: int(scrape.Int(img, "imageWidth")), Height: int(scrape.Int(img, "imageHeight")),
				})
			}
		}
		return m, nil
	}
	for _, b := range scrape.List(v, "bitrateInfo") {
		addr := scrape.Get(b, "PlayAddr")
		u := scrape.Str(addr, "UrlList", -1)
		if u == "" {
			continue
		}
		vcodec := "avc1"
		if strings.Contains(scrape.Str(b, "CodecType"), "265") {
			vcodec = "hvc1"
		}
		m.Formats = append(m.Formats, media.Format{
			ID: scrape.Str(b, "GearName"), Kind: media.AV, Protocol: media.HTTPS, Ext: "mp4",
			URL:     u,
			VCodec:  vcodec,
			ACodec:  "mp4a",
			Width:   int(scrape.Int(addr, "Width")),
			Height:  int(scrape.Int(addr, "Height")),
			Bitrate: int(scrape.Int(b, "Bitrate")),
			Size:    scrape.Int(addr, "DataSize"),
		})
	}
	if u := scrape.Str(v, "playAddr"); u != "" && len(m.Formats) == 0 {
		m.Formats = append(m.Formats, media.Format{
			ID: "play", Kind: media.AV, Protocol: media.HTTPS, Ext: "mp4", URL: u,
			Width: int(scrape.Int(v, "width")), Height: int(scrape.Int(v, "height")),
		})
	}
	if len(m.Formats) == 0 && len(m.Images) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "TikTok gave no stream for this video")
	}
	return m, nil
}
