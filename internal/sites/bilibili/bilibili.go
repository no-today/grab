// bilibili 模块入口。
// 路由 短链 / 普通稿件（含多 P）/ 番剧 ep·ss 三类地址，产出单视频或条目列表。
package bilibili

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

const site = "Bilibili"

var (
	bvRe = regexp.MustCompile(`(BV[0-9A-Za-z]{10})`)
	avRe = regexp.MustCompile(`(?i)/video/av(\d+)`)
	pgRe = regexp.MustCompile(`/bangumi/play/(ep|ss)(\d+)`)
)

// Extractor 是本站点的解析器，由 sites/all 装配。
var Extractor extractor.Extractor = bilibili{}

type bilibili struct{}

func (bilibili) Name() string { return site }

func (bilibili) Match(u *url.URL) bool {
	if extractor.HostIs(u, "b23.tv", "bili2233.cn") {
		return true
	}
	if !extractor.HostIs(u, "bilibili.com") {
		return false
	}
	return bvRe.MatchString(u.Path) || avRe.MatchString(u.Path) || pgRe.MatchString(u.Path) ||
		u.Query().Get("bvid") != ""
}

func (bilibili) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	if extractor.HostIs(u, "b23.tv", "bili2233.cn") {
		full, err := env.HTTP.Expand(ctx, httpx.Req{URL: u.String()})
		if err != nil {
			return nil, err
		}
		return env.Resolve(ctx, full)
	}
	a := newAPI(ctx, env.HTTP)
	if m := pgRe.FindStringSubmatch(u.Path); m != nil {
		return bangumi(ctx, a, m[1], m[2])
	}
	q := url.Values{}
	switch {
	case bvRe.MatchString(u.Path):
		q.Set("bvid", bvRe.FindString(u.Path))
	case u.Query().Get("bvid") != "":
		q.Set("bvid", u.Query().Get("bvid"))
	default:
		q.Set("aid", avRe.FindStringSubmatch(u.Path)[1])
	}
	page, _ := strconv.Atoi(u.Query().Get("p"))
	return video(ctx, a, q, page)
}

// video 解析普通稿件。多 P 且未指定 p 时返回条目列表，每条为带 ?p= 的地址。
func video(ctx context.Context, a *api, q url.Values, page int) (*media.Media, error) {
	view, err := a.get(ctx, "/x/web-interface/view", q)
	if err != nil {
		return nil, err
	}
	bvid := scrape.Str(view, "bvid")
	pageURL := "https://www.bilibili.com/video/" + bvid
	pages := scrape.List(view, "pages")
	if len(pages) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "the video lists no parts")
	}
	m := &media.Media{
		Site:        site,
		ID:          bvid,
		Title:       scrape.Str(view, "title"),
		Author:      scrape.Str(view, "owner", "name"),
		Description: scrape.Str(view, "desc"),
		PageURL:     pageURL,
		Thumbnail:   https(scrape.Str(view, "pic")),
		Published:   scrape.Unix(view, "pubdate"),
		Headers:     map[string]string{"Referer": home},
	}
	if len(pages) > 1 && page == 0 {
		for i, p := range pages {
			m.Entries = append(m.Entries, media.Entry{
				URL:   fmt.Sprintf("%s?p=%d", pageURL, i+1),
				Title: scrape.Str(p, "part"),
			})
		}
		return m, nil
	}
	idx := max(page, 1) - 1
	if idx >= len(pages) {
		return nil, media.Errorf(media.ErrNotFound, site, "this video has no part %d", page)
	}
	p := pages[idx]
	if len(pages) > 1 {
		m.ID = fmt.Sprintf("%s_p%d", bvid, idx+1)
		m.Title += " - " + scrape.Str(p, "part")
		m.PageURL = fmt.Sprintf("%s?p=%d", pageURL, idx+1)
	}
	m.Duration = media.Seconds(time.Duration(scrape.Int(p, "duration")) * time.Second)

	pq := playQuery()
	pq.Set("bvid", bvid)
	pq.Set("cid", scrape.Str(p, "cid"))
	play, err := a.signed(ctx, "/x/player/wbi/playurl", pq)
	if err != nil {
		return nil, err
	}
	m.Formats = playFormats(play)
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "Bilibili gave no stream this tool can read")
	}
	m.Subtitles, m.Chapters = playerInfo(ctx, a, bvid, scrape.Str(p, "cid"))
	if m.Chapters == nil {
		m.Chapters = extractor.DescriptionChapters(m.Description, m.Duration.D())
	}
	return m, nil
}

// playerInfo 读取稿件字幕轨与分段章节（view_points）。B 站只向登录用户返回字幕；失败不影响视频本身。
func playerInfo(ctx context.Context, a *api, bvid, cid string) ([]media.Subtitle, []media.Chapter) {
	d, err := a.signed(ctx, "/x/player/wbi/v2", url.Values{"bvid": {bvid}, "cid": {cid}})
	if err != nil {
		return nil, nil
	}
	var chapters []media.Chapter
	for _, v := range scrape.List(d, "view_points") {
		if title := scrape.Str(v, "content"); title != "" {
			chapters = append(chapters, media.Chapter{Start: media.Seconds(time.Duration(scrape.Int(v, "from")) * time.Second), Title: title})
		}
	}
	return subtitles(d), chapters
}

// subtitles 读取 player/v2 应答中的字幕轨。
func subtitles(d any) []media.Subtitle {
	var out []media.Subtitle
	for _, s := range scrape.List(d, "subtitle", "subtitles") {
		u := scrape.Str(s, "subtitle_url")
		if u == "" {
			continue
		}
		if strings.HasPrefix(u, "//") {
			u = "https:" + u
		}
		lang := scrape.Str(s, "lan")
		out = append(out, media.Subtitle{
			Lang: strings.TrimPrefix(lang, "ai-"),
			Name: scrape.Str(s, "lan_doc"),
			Auto: strings.HasPrefix(lang, "ai-") || scrape.Int(s, "type") == 1,
			URL:  u,
			Ext:  "bcc",
		})
	}
	return out
}

// bangumi 解析番剧。ss 地址返回全部剧集条目；ep 地址返回单集。
func bangumi(ctx context.Context, a *api, kind, id string) (*media.Media, error) {
	key := map[string]string{"ep": "ep_id", "ss": "season_id"}[kind]
	season, err := a.get(ctx, "/pgc/view/web/season", url.Values{key: {id}})
	if err != nil {
		return nil, err
	}
	episodes := scrape.List(season, "episodes")
	if len(episodes) == 0 {
		return nil, media.Errorf(media.ErrNotFound, site, "this show has no episodes yet")
	}
	m := &media.Media{
		Site:        site,
		Title:       scrape.Str(season, "title"),
		Description: scrape.Str(season, "evaluate"),
		Thumbnail:   https(scrape.Str(season, "cover")),
		Headers:     map[string]string{"Referer": home},
	}
	if kind == "ss" {
		m.ID = "ss" + id
		m.PageURL = "https://www.bilibili.com/bangumi/play/ss" + id
		for _, ep := range episodes {
			m.Entries = append(m.Entries, media.Entry{
				URL:   "https://www.bilibili.com/bangumi/play/ep" + scrape.Str(ep, "ep_id"),
				Title: episodeTitle(ep),
			})
		}
		return m, nil
	}
	var ep any
	for _, e := range episodes {
		if scrape.Str(e, "ep_id") == id {
			ep = e
		}
	}
	if ep == nil {
		return nil, media.Errorf(media.ErrNotFound, site, "Bilibili didn't list episode %s", id)
	}
	m.ID = "ep" + id
	m.Title += " " + episodeTitle(ep)
	m.PageURL = "https://www.bilibili.com/bangumi/play/ep" + id
	m.Duration = media.Seconds(time.Duration(scrape.Int(ep, "duration")) * time.Millisecond)
	m.Published = scrape.Unix(ep, "pub_time")

	pq := playQuery()
	pq.Set("ep_id", id)
	pq.Set("cid", scrape.Str(ep, "cid"))
	play, err := a.get(ctx, "/pgc/player/web/v2/playurl", pq)
	if err != nil {
		return nil, err
	}
	m.Formats = playFormats(scrape.Get(play, "video_info"))
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrLoginRequired, site, "this episode is for members: pass --cookies from an account with a membership")
	}
	return m, nil
}

// playQuery：qn=127 请求最高画质，fnval=4048 请求 DASH+HDR+4K+杜比+8K+AV1 全集，try_look=1 允许未登录试看高画质。
func playQuery() url.Values {
	return url.Values{
		"qn": {"127"}, "fnval": {"4048"}, "fnver": {"0"}, "fourk": {"1"}, "try_look": {"1"},
	}
}

func episodeTitle(ep any) string {
	t := scrape.Str(ep, "title")
	if lt := scrape.Str(ep, "long_title"); lt != "" {
		t += " " + lt
	}
	return t
}

func https(u string) string {
	if len(u) > 5 && u[:5] == "http:" {
		return "https:" + u[5:]
	}
	return u
}
