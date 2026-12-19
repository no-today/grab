// x 模块入口：X（原 Twitter）的推文视频、GIF 与图片。
// 经官方嵌入组件使用的 syndication 接口取推文 JSON，免登录；视频是音画合一的 MP4 直链，另附 HLS 清单。
package x

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	site = "X"
	api  = "https://cdn.syndication.twimg.com/tweet-result"
)

// statusRe 匹配 /<用户>/status/<ID>、/i/status/<ID>、/i/web/status/<ID>，可带 /video/N 或 /photo/N 指定第几个媒体。
var (
	statusRe = regexp.MustCompile(`^/(?:i/web|[^/]+)/status(?:es)?/(\d+)(?:/(?:video|photo)/([1-4]))?`)
	sizeRe   = regexp.MustCompile(`/(\d+)x(\d+)/`)
)

// Extractor 是本站点的解析器，由 sites/all 装配。
var Extractor extractor.Extractor = xsite{}

type xsite struct{}

func (xsite) Name() string { return site }

func (xsite) Match(u *url.URL) bool {
	return extractor.HostIs(u, "x.com", "twitter.com") && statusRe.MatchString(u.Path)
}

func (xsite) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	m := statusRe.FindStringSubmatch(u.Path)
	id := m[1]
	pick, _ := strconv.Atoi(m[2]) // 0 表示未指定
	q := url.Values{"id": {id}, "token": {token(id)}, "lang": {"en"}}
	var tweet any
	if err := env.HTTP.JSON(ctx, httpx.Req{URL: api + "?" + q.Encode()}, &tweet); err != nil {
		return nil, err
	}
	return fromTweet(tweet, pick)
}

// fromTweet 把推文转成 Media。pick 为 1 起的媒体序号，0 表示由媒体数量决定：
// 一个视频或 GIF 直接成流；多个时展开为条目；只有图片时成图集。
func fromTweet(tweet any, pick int) (*media.Media, error) {
	if scrape.Str(tweet, "__typename") == "TweetTombstone" {
		return nil, media.Errorf(media.ErrLoginRequired, site,
			"X shows this post only to signed-in viewers, which grab does not support yet: %s", scrape.Str(tweet, "tombstone", "text", "text"))
	}
	id := scrape.Str(tweet, "id_str")
	screen := scrape.Str(tweet, "user", "screen_name")
	base := &media.Media{
		Site:    site,
		ID:      id,
		Title:   title(tweet, screen),
		Author:  scrape.Str(tweet, "user", "name"),
		PageURL: "https://x.com/" + screen + "/status/" + id,
	}
	if t, err := time.Parse(time.RFC3339, scrape.Str(tweet, "created_at")); err == nil {
		base.Published = t
	}
	items := scrape.List(tweet, "mediaDetails")
	if len(items) == 0 {
		return nil, media.Errorf(media.ErrNotFound, site, "this post has no video or photo")
	}
	if pick > 0 {
		if pick > len(items) {
			return nil, media.Errorf(media.ErrNotFound, site, "this post has %d media, not %d", len(items), pick)
		}
		return withItem(base, items[pick-1], pick, len(items) > 1)
	}
	var videos []int // mediaDetails 中视频与 GIF 的 1 起序号
	for i, it := range items {
		if t := scrape.Str(it, "type"); t == "video" || t == "animated_gif" {
			videos = append(videos, i+1)
		}
	}
	switch {
	case len(videos) == 1:
		return withItem(base, items[videos[0]-1], videos[0], len(items) > 1)
	case len(videos) > 1:
		for _, n := range videos {
			base.Entries = append(base.Entries, media.Entry{
				URL: fmt.Sprintf("%s/video/%d", base.PageURL, n), Title: fmt.Sprintf("%s (%d)", base.Title, n),
			})
		}
		return base, nil
	}
	for _, it := range items {
		base.Images = append(base.Images, image(it))
	}
	return base, nil
}

// withItem 填入第 n 个媒体；推文含多个媒体时 ID 带序号，避免文件名相撞。
func withItem(m *media.Media, it any, n int, many bool) (*media.Media, error) {
	if many {
		m.ID = fmt.Sprintf("%s_%d", m.ID, n)
		m.PageURL = fmt.Sprintf("%s/video/%d", m.PageURL, n)
	}
	m.Thumbnail = scrape.Str(it, "media_url_https")
	if scrape.Str(it, "type") == "photo" {
		m.Images = []media.Image{image(it)}
		return m, nil
	}
	m.Duration = media.Seconds(time.Duration(scrape.Int(it, "video_info", "duration_millis")) * time.Millisecond)
	m.Formats = formats(it)
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "X gave no stream for this video")
	}
	return m, nil
}

func formats(it any) []media.Format {
	kind := media.AV
	if scrape.Str(it, "type") == "animated_gif" {
		kind = media.Video // GIF 转成的 MP4 没有声音
	}
	ow, oh := int(scrape.Int(it, "original_info", "width")), int(scrape.Int(it, "original_info", "height"))
	var out []media.Format
	for _, v := range scrape.List(it, "video_info", "variants") {
		u := scrape.Str(v, "url")
		switch scrape.Str(v, "content_type") {
		case "video/mp4":
			w, h := ow, oh
			if s := sizeRe.FindStringSubmatch(u); s != nil {
				w, _ = strconv.Atoi(s[1])
				h, _ = strconv.Atoi(s[2])
			}
			out = append(out, media.Format{
				ID: fmt.Sprintf("mp4-%d", h), Kind: kind, Protocol: media.HTTPS, Ext: "mp4", URL: u,
				Width: w, Height: h, Bitrate: int(scrape.Int(v, "bitrate")),
			})
		case "application/x-mpegURL":
			out = append(out, media.Format{ID: "hls", Kind: kind, Protocol: media.HLS, Ext: "mp4", URL: u})
		}
	}
	return out
}

// image 取原图：pbs.twimg.com 以 name=orig 返回未压缩尺寸。
func image(it any) media.Image {
	return media.Image{
		URL:    scrape.Str(it, "media_url_https") + "?name=orig",
		Width:  int(scrape.Int(it, "original_info", "width")),
		Height: int(scrape.Int(it, "original_info", "height")),
	}
}

// title 取推文正文，去掉指向媒体自身的 t.co 短链；正文为空时用作者名。
func title(tweet any, screen string) string {
	text := scrape.Str(tweet, "text")
	for _, m := range scrape.List(tweet, "entities", "media") {
		text = strings.ReplaceAll(text, scrape.Str(m, "url"), "")
	}
	if text = strings.TrimSpace(text); text != "" {
		return text
	}
	return "Post by @" + screen
}
