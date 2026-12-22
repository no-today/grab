// ytdlp 模块的转换器：把 yt-dlp 的 info JSON 转为 media.Media。
// 只保留 grab 自己能取的流与能解析的字幕；字段含义以 yt-dlp 的 extractor/common.py 为准。
package ytdlp

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
)

// none 是 yt-dlp 表示「没有这条流」的编码名；字段缺失表示未知，两者不同。
const none = "none"

type info struct {
	Type         string           `json:"_type"`
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Uploader     string           `json:"uploader"`
	Channel      string           `json:"channel"`
	Description  string           `json:"description"`
	WebpageURL   string           `json:"webpage_url"`
	ExtractorKey string           `json:"extractor_key"`
	Thumbnail    string           `json:"thumbnail"`
	Duration     float64          `json:"duration"`
	Timestamp    float64          `json:"timestamp"`
	UploadDate   string           `json:"upload_date"`
	IsLive       bool             `json:"is_live"`
	Language     string           `json:"language"`
	Formats      []format         `json:"formats"`
	Chapters     []chapter        `json:"chapters"`
	Subtitles    map[string][]sub `json:"subtitles"`
	AutoCaptions map[string][]sub `json:"automatic_captions"`
	Entries      []entry          `json:"entries"`
}

type format struct {
	ID          string            `json:"format_id"`
	Note        string            `json:"format_note"`
	URL         string            `json:"url"`
	ManifestURL string            `json:"manifest_url"`
	Protocol    string            `json:"protocol"`
	Ext         string            `json:"ext"`
	VCodec      string            `json:"vcodec"`
	ACodec      string            `json:"acodec"`
	Resolution  string            `json:"resolution"`
	Width       float64           `json:"width"`
	Height      float64           `json:"height"`
	FPS         float64           `json:"fps"`
	TBR         float64           `json:"tbr"` // kbit/s
	Size        float64           `json:"filesize"`
	Language    string            `json:"language"`
	LangPref    float64           `json:"language_preference"`
	DRM         any               `json:"has_drm"` // true、false 或 "maybe"
	Headers     map[string]string `json:"http_headers"`
	Cookies     string            `json:"cookies"`
}

type chapter struct {
	Start float64 `json:"start_time"`
	Title string  `json:"title"`
}

type sub struct {
	URL      string `json:"url"`
	Ext      string `json:"ext"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
}

type entry struct {
	URL        string `json:"url"`
	WebpageURL string `json:"webpage_url"`
	Title      string `json:"title"`
}

func (in *info) media() (*media.Media, error) {
	m := &media.Media{
		Site:        in.ExtractorKey,
		ID:          in.ID,
		Title:       in.Title,
		Author:      cmp.Or(in.Uploader, in.Channel),
		Description: in.Description,
		PageURL:     in.WebpageURL,
		Thumbnail:   in.Thumbnail,
		Duration:    seconds(in.Duration),
		Published:   in.published(),
		Live:        in.IsLive,
	}
	if in.Type == "playlist" || in.Type == "multi_video" {
		for _, e := range in.Entries {
			if u := cmp.Or(e.WebpageURL, e.URL); strings.HasPrefix(u, "http") && u != in.WebpageURL {
				m.Entries = append(m.Entries, media.Entry{URL: u, Title: e.Title})
			}
		}
		if len(m.Entries) == 0 {
			return nil, media.Errorf(media.ErrNotFound, name, "the list has no videos")
		}
		return m, nil
	}
	m.Formats = in.formats()
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrUnsupported, name, "no streams this tool can read")
	}
	for _, c := range in.Chapters {
		m.Chapters = append(m.Chapters, media.Chapter{Start: seconds(c.Start), Title: c.Title})
	}
	m.Subtitles = append(tracks(in.Subtitles, false), tracks(in.spoken(), true)...)
	return m, nil
}

func (in *info) published() time.Time {
	if in.Timestamp > 0 {
		return time.Unix(int64(in.Timestamp), 0).UTC()
	}
	t, _ := time.Parse("20060102", in.UploadDate)
	return t
}

func seconds(s float64) media.Seconds { return media.Seconds(s * float64(time.Second)) }

// formats 转换直链与 HLS 流。逐段列出的 DASH 流没有单一地址，只在别无选择时退回整份清单，由 ffmpeg 选流。
func (in *info) formats() []media.Format {
	var out []media.Format
	manifest := format{}
	top := 0.0 // 最高的语言偏好即原声
	for _, f := range in.Formats {
		top = max(top, f.LangPref)
	}
	for _, f := range in.Formats {
		if f.DRM == true || f.kind() == 0 {
			continue
		}
		var proto media.Protocol
		ext := f.Ext
		switch f.Protocol {
		case "http", "https":
			proto = media.HTTPS
		case "m3u8", "m3u8_native":
			proto, ext = media.HLS, "mp4"
		case "http_dash_segments":
			manifest = f
			continue
		default:
			continue
		}
		out = append(out, media.Format{
			ID: f.ID, Kind: f.kind(), Protocol: proto, URL: f.URL, Ext: ext,
			VCodec: codec(f.VCodec), ACodec: codec(f.ACodec),
			Width: int(f.Width), Height: int(f.Height), FPS: f.FPS,
			Bitrate: int(f.TBR * 1000), Size: int64(f.Size),
			Lang: f.Language, Default: top > 0 && f.LangPref == top, Note: f.Note, Headers: f.headers(),
		})
	}
	if len(out) == 0 && manifest.ManifestURL != "" {
		out = append(out, media.Format{ID: "dash", Kind: media.AV, Protocol: media.DASH, URL: manifest.ManifestURL, Ext: "mp4", Headers: manifest.headers()})
	}
	return out
}

// kind 只把明确写着 none 的一侧视为没有；编码未知时假定有。
func (f *format) kind() media.Kind {
	k := media.AV
	if f.VCodec == none || f.Resolution == "audio only" {
		k &^= media.Video
	}
	if f.ACodec == none {
		k &^= media.Audio
	}
	return k
}

func codec(s string) string {
	if s == none {
		return ""
	}
	return s
}

// headers 合并请求头与该流要求的 Cookie。这些 Cookie 是 yt-dlp 匿名访问时由站点下发的。
func (f *format) headers() map[string]string {
	h := maps.Clone(f.Headers)
	if c := cookieHeader(f.Cookies); c != "" {
		if h == nil {
			h = map[string]string{}
		}
		h["Cookie"] = c
	}
	return h
}

// cookieAttrs 是 yt-dlp 在 cookies 字段里附在每个 Cookie 后的属性，不属于请求头。
var cookieAttrs = []string{"domain", "path", "secure", "expires", "version"}

// cookieHeader 把「a=1; Domain=.x; Path=/; b=2; Domain=.x」转为「a=1; b=2」。
func cookieHeader(s string) string {
	var out []string
	for part := range strings.SplitSeq(s, ";") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if !ok || slices.Contains(cookieAttrs, strings.ToLower(k)) {
			continue
		}
		out = append(out, k+"="+strings.Trim(v, `"`))
	}
	return strings.Join(out, "; ")
}

// origSuffix 是 YouTube 自动字幕中原声轨的后缀，其余上百条都是机器翻译。
const origSuffix = "-orig"

// maxAutoLangs 以内的自动字幕全部保留；更多时视为机器翻译列表，只留原声语言。
const maxAutoLangs = 3

// spoken 从自动字幕中挑出原声语言的轨。
func (in *info) spoken() map[string][]sub {
	out := map[string][]sub{}
	for lang, s := range in.AutoCaptions {
		if base, ok := strings.CutSuffix(lang, origSuffix); ok {
			out[base] = s
		}
	}
	if len(out) > 0 {
		return out
	}
	if s, ok := in.AutoCaptions[in.Language]; ok {
		return map[string][]sub{in.Language: s}
	}
	if len(in.AutoCaptions) <= maxAutoLangs {
		return in.AutoCaptions
	}
	return nil
}

// tracks 为每种语言取一条 vtt 或 srt，按语言排序以保证输出稳定。
func tracks(subs map[string][]sub, auto bool) []media.Subtitle {
	var out []media.Subtitle
	for _, lang := range slices.Sorted(maps.Keys(subs)) {
		for _, ext := range []string{"vtt", "srt"} {
			i := slices.IndexFunc(subs[lang], func(s sub) bool {
				return s.Ext == ext && s.URL != "" && !strings.HasPrefix(s.Protocol, "m3u8")
			})
			if i >= 0 {
				s := subs[lang][i]
				out = append(out, media.Subtitle{Lang: lang, Name: s.Name, Auto: auto, URL: s.URL, Ext: ext})
				break
			}
		}
	}
	return out
}
