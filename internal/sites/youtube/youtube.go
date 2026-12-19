// youtube 模块入口。
// 视频地址走 访客身份 → 多客户端 player 请求 → 批量解密 → 合并格式；列表与频道地址转交 playlist.go。
package youtube

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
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
	site   = "YouTube"
	origin = "https://www.youtube.com"
	swData = origin + "/sw.js_data"
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Extractor 是本站点的解析器，由 sites/all 装配。
var Extractor extractor.Extractor = youtube{}

type youtube struct{}

func (youtube) Name() string { return site }

func (youtube) Match(u *url.URL) bool {
	return extractor.HostIs(u, "youtube.com", "youtu.be", "youtube-nocookie.com") && (videoID(u) != "" || isListURL(u))
}

// videoID 识别 watch、youtu.be、shorts、embed、live、v 六种地址形态。
func videoID(u *url.URL) string {
	if extractor.HostIs(u, "youtu.be") {
		return validID(strings.Trim(u.Path, "/"))
	}
	if v := u.Query().Get("v"); v != "" {
		return validID(v)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 {
		switch parts[0] {
		case "shorts", "embed", "live", "v", "e":
			return validID(parts[1])
		}
	}
	return ""
}

func validID(s string) string {
	if idRe.MatchString(s) {
		return s
	}
	return ""
}

// Extract 带视频 ID 的地址解析单个视频（watch?v=…&list=… 亦然）；否则按播放列表或频道展开为条目。
func (youtube) Extract(ctx context.Context, env *extractor.Env, u *url.URL) (*media.Media, error) {
	id := videoID(u)
	if id == "" {
		return list(ctx, env.HTTP, u, env.Limit)
	}
	visitor := visitorData(ctx, env.HTTP)
	auth := authHeader(env.HTTP)
	clients := anonClients
	if auth != "" {
		clients = authedClients
	}

	var (
		pl       *player
		answers  []any
		pool     = streamPool{canSolve: env.JS != nil}
		problems []error
		hls      string
	)
	for _, c := range clients {
		if c.needsJS && pl == nil {
			p, err := loadPlayer(ctx, env.HTTP)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			pl = p
		}
		a := auth
		if !c.signIn {
			a = ""
		}
		resp, err := callPlayer(ctx, env.HTTP, c, id, visitor, a, pl)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if err := playability(resp); err != nil {
			problems = append(problems, err)
			continue
		}
		answers = append(answers, resp)
		if hls == "" {
			hls = scrape.Str(resp, "streamingData", "hlsManifestUrl")
		}
		for _, s := range parseStreams(scrape.Get(resp, "streamingData"), c) {
			if !c.needsJS {
				s.n, s.sig = "", ""
			}
			pool.add(s)
		}
	}
	if len(answers) == 0 {
		return nil, pickProblem(problems)
	}

	formats, err := decode(ctx, env, pl, pool.streams)
	if err != nil {
		return nil, err
	}
	if hls != "" {
		formats = append(formats, media.Format{ID: "hls", Kind: media.AV, Protocol: media.HLS, URL: hls, Ext: "mp4", Note: "HLS manifest"})
	}
	if len(formats) == 0 && pool.skipped {
		return nil, errNoRuntime()
	}
	if len(formats) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "YouTube gave no streams this tool can read")
	}
	m := buildMedia(id, answers, formats)
	if m.Title == "" || m.Published.IsZero() {
		fillMeta(ctx, env.HTTP, m, visitor, auth)
	}
	m.Chapters = extractor.DescriptionChapters(m.Description, m.Duration.D()) // YouTube 的章节即简介里的时刻目录
	return m, nil
}

// fillMeta 补全取流客户端缺失的元数据：TV 与 visionOS 的应答常无标题、作者与发布日期，
// web 客户端即便答 UNPLAYABLE 也带完整 videoDetails 与 microformat。失败时保持原样。
func fillMeta(ctx context.Context, c *httpx.Client, m *media.Media, visitor, auth string) {
	resp, err := callPlayer(ctx, c, web, m.ID, visitor, auth, nil)
	if err != nil {
		return
	}
	meta := buildMedia(m.ID, []any{resp}, nil)
	m.Title = cmp.Or(m.Title, meta.Title)
	m.Author = cmp.Or(m.Author, meta.Author)
	m.Description = cmp.Or(m.Description, meta.Description)
	if m.Published.IsZero() {
		m.Published = meta.Published
	}
	if m.Duration == 0 {
		m.Duration = meta.Duration
	}
}

// decode 对需要 JS 的流批量求解；无挑战时直接放行。
func decode(ctx context.Context, env *extractor.Env, pl *player, streams []stream) ([]media.Format, error) {
	var nChal, sigChal []string
	nSeen, sigSeen := map[string]bool{}, map[string]bool{}
	for _, s := range streams {
		if s.n != "" && !nSeen[s.n] {
			nSeen[s.n] = true
			nChal = append(nChal, s.n)
		}
		if s.sig != "" && !sigSeen[s.sig] {
			sigSeen[s.sig] = true
			sigChal = append(sigChal, s.sig)
		}
	}
	if len(nChal)+len(sigChal) == 0 || pl == nil {
		return applySolutions(streams, nil, nil), nil
	}
	n, sig, err := pl.solve(ctx, env, nChal, sigChal)
	if err != nil {
		return nil, err
	}
	return applySolutions(streams, n, sig), nil
}

func callPlayer(ctx context.Context, c *httpx.Client, cl client, id, visitor, auth string, pl *player) (any, error) {
	body := map[string]any{
		"videoId":        id,
		"contentCheckOk": true,
		"racyCheckOk":    true,
	}
	if cl.needsJS && pl != nil && pl.sts > 0 {
		body["playbackContext"] = map[string]any{"contentPlaybackContext": map[string]any{
			"html5Preference": "HTML5_PREF_WANTS", "signatureTimestamp": pl.sts,
		}}
	}
	return innertube(ctx, c, cl, "player", body, visitor, auth)
}

// innertube 以客户端身份 cl 调用 /youtubei/v1/{endpoint}：补全 context.client 与身份请求头。
func innertube(ctx context.Context, c *httpx.Client, cl client, endpoint string, body map[string]any, visitor, auth string) (any, error) {
	cc := map[string]any{"clientName": cl.name, "clientVersion": cl.version, "userAgent": cl.ua, "hl": "en", "gl": "US"}
	for k, v := range cl.extra {
		cc[k] = v
	}
	if visitor != "" {
		cc["visitorData"] = visitor
	}
	body["context"] = map[string]any{"client": cc}
	h := map[string]string{
		"User-Agent":               cl.ua,
		"Origin":                   origin,
		"X-Origin":                 origin,
		"X-YouTube-Client-Name":    fmt.Sprint(cl.id),
		"X-YouTube-Client-Version": cl.version,
	}
	if visitor != "" {
		h["X-Goog-Visitor-Id"] = visitor
	}
	if auth != "" {
		h["Authorization"] = auth
		h["X-Goog-AuthUser"] = "0"
	}
	var resp any
	err := c.JSON(ctx, httpx.Req{URL: origin + "/youtubei/v1/" + endpoint + "?prettyPrint=false", Header: h, JSON: body}, &resp)
	return resp, err
}

// playability 把 playabilityStatus 映射为分类错误。
func playability(resp any) error {
	status := scrape.Str(resp, "playabilityStatus", "status")
	reason := scrape.Str(resp, "playabilityStatus", "reason")
	switch status {
	case "OK", "":
		if scrape.Get(resp, "streamingData") == nil {
			return media.Errorf(media.ErrChanged, site, "the player answer has no streams")
		}
		return nil
	case "LOGIN_REQUIRED":
		if strings.Contains(reason, "not a bot") {
			return media.Errorf(media.ErrRateLimited, site, "%s: pass --cookies from a signed-in browser", reason)
		}
		return media.Errorf(media.ErrLoginRequired, site, "%s", reason)
	case "ERROR":
		return media.Errorf(media.ErrNotFound, site, "%s", reason)
	case "UNPLAYABLE":
		if strings.Contains(strings.ToLower(reason), "country") {
			return media.Errorf(media.ErrGeoBlocked, site, "%s", reason)
		}
	}
	return media.Errorf(media.ErrNotFound, site, "YouTube won't play this video (%s): %s", status, reason)
}

// pickProblem 优先返回信息量最大的错误：分类明确者胜过网络错误。
func pickProblem(errs []error) error {
	for _, want := range []media.Code{media.ErrNotFound, media.ErrLoginRequired, media.ErrGeoBlocked, media.ErrRateLimited, media.ErrNeedsRuntime} {
		for _, e := range errs {
			if media.CodeOf(e) == want {
				return e
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return media.Errorf(media.ErrChanged, site, "no client gave an answer")
}

func visitorData(ctx context.Context, c *httpx.Client) string {
	text, err := c.Text(ctx, httpx.Req{URL: swData})
	if err != nil {
		return ""
	}
	data, ok := scrape.JSONAfter(text, ")]}'")
	if !ok {
		return ""
	}
	return scrape.Str(data, 0, 2, 0, 0, 13)
}

// authHeader 由登录 Cookie 生成 SAPISIDHASH 授权头；未登录返回空串。
func authHeader(c *httpx.Client) string {
	ts := fmt.Sprint(time.Now().Unix())
	hash := func(scheme, secret string) string {
		sum := sha1.Sum([]byte(ts + " " + secret + " " + origin))
		return scheme + " " + ts + "_" + hex.EncodeToString(sum[:])
	}
	p1 := c.Cookie(origin, "__Secure-1PAPISID")
	p3 := c.Cookie(origin, "__Secure-3PAPISID")
	sapisid := c.Cookie(origin, "SAPISID")
	if sapisid == "" {
		sapisid = p3 // 只含 Secure 变体的 Cookie 文件同样代表登录态
	}
	if sapisid == "" {
		return ""
	}
	parts := []string{hash("SAPISIDHASH", sapisid)}
	if p1 != "" {
		parts = append(parts, hash("SAPISID1PHASH", p1))
	}
	if p3 != "" {
		parts = append(parts, hash("SAPISID3PHASH", p3))
	}
	return strings.Join(parts, " ")
}

// buildMedia 从多个客户端应答中逐字段取首个非空值：TV 客户端常缺标题，visionOS 常缺字幕。
func buildMedia(id string, answers []any, formats []media.Format) *media.Media {
	str := func(path ...any) string {
		for _, a := range answers {
			if v := scrape.Str(a, path...); v != "" {
				return v
			}
		}
		return ""
	}
	m := &media.Media{
		Site:        site,
		ID:          id,
		Title:       str("videoDetails", "title"),
		Author:      str("videoDetails", "author"),
		Description: str("videoDetails", "shortDescription"),
		PageURL:     origin + "/watch?v=" + id,
		Thumbnail:   "https://i.ytimg.com/vi/" + id + "/maxresdefault.jpg",
		Live:        scrape.Get(answers[0], "videoDetails", "isLive") == true,
		Formats:     formats,
	}
	if secs, err := strconv.Atoi(str("videoDetails", "lengthSeconds")); err == nil {
		m.Duration = media.Seconds(time.Duration(secs) * time.Second)
	}
	if t, err := time.Parse(time.RFC3339, str("microformat", "playerMicroformatRenderer", "publishDate")); err == nil {
		m.Published = t
	}
	var tracks []any
	for _, a := range answers {
		if tracks = scrape.List(a, "captions", "playerCaptionsTracklistRenderer", "captionTracks"); tracks != nil {
			break
		}
	}
	for _, tr := range tracks {
		base := scrape.Str(tr, "baseUrl")
		if base == "" {
			continue
		}
		m.Subtitles = append(m.Subtitles, media.Subtitle{
			Lang: scrape.Str(tr, "languageCode"),
			Name: scrape.Str(tr, "name", "simpleText") + scrape.Str(tr, "name", "runs", 0, "text"),
			Auto: scrape.Str(tr, "kind") == "asr",
			URL:  base + "&fmt=vtt",
			Ext:  "vtt",
		})
	}
	return m
}
