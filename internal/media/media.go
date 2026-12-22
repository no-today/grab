// media 模块的数据契约。
// 站点提取器产出 Media，download 消费 Media。
// 两端只经此模型耦合。
package media

import (
	"math"
	"strconv"
	"time"
)

// Protocol 描述一个 Format 的取流方式。
type Protocol string

const (
	HTTPS Protocol = "https" // 单个文件，支持 Range 分段并发
	HLS   Protocol = "hls"   // m3u8 清单
	DASH  Protocol = "dash"  // mpd 清单
)

// Kind 是位集：一个 Format 携带视频、音频或两者。
type Kind uint8

const (
	Video Kind = 1 << iota
	Audio
	AV = Video | Audio
)

func (k Kind) Has(x Kind) bool { return k&x == x }

func (k Kind) String() string {
	switch k {
	case AV:
		return "av"
	case Video:
		return "video"
	case Audio:
		return "audio"
	}
	return "unknown"
}

// Format 是一条可下载的流。Headers 覆盖 Media.Headers 中的同名项。
type Format struct {
	ID       string            `json:"id"`
	Kind     Kind              `json:"kind"`
	Protocol Protocol          `json:"protocol"`
	URL      string            `json:"url,omitempty"` // 签名直链，常含本机出口 IP；info 默认不输出
	Ext      string            `json:"ext"`
	VCodec   string            `json:"vcodec,omitempty"`
	ACodec   string            `json:"acodec,omitempty"`
	Width    int               `json:"width,omitempty"`
	Height   int               `json:"height,omitempty"`
	FPS      float64           `json:"fps,omitempty"`
	Bitrate  int               `json:"bitrate,omitempty"` // bit/s
	Size     int64             `json:"size,omitempty"`    // byte，未知为 0
	Lang     string            `json:"lang,omitempty"`
	Default  bool              `json:"default,omitempty"` // 多音轨时的原声或默认轨
	Note     string            `json:"note,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

type Image struct {
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Subtitle 是一条字幕轨。Ext 为源格式：vtt、srt 原样落盘；ass 只见于本地文件；bcc（B 站 JSON）由 download 转为 srt。
type Subtitle struct {
	Lang string `json:"lang"`
	Name string `json:"name,omitempty"`
	Auto bool   `json:"auto,omitempty"` // 语音识别或 AI 生成
	// Forced 表示本地文件把这条轨标为只翻译外语对白；标记常有误，是否残缺要看内容。
	Forced bool   `json:"forced,omitempty"`
	URL    string `json:"url,omitempty"`
	Ext    string `json:"ext"`
}

// Chapter 是作者划分的一节，按 Start 升序排列，到下一节开始为止。
type Chapter struct {
	Start Seconds `json:"start"`
	Title string  `json:"title"`
}

// Entry 指向另一个可被重新解析的页面，构成播放列表。
type Entry struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// Media 是一次解析的完整结果。
// Formats、Images、Entries 至少一项非空：视频、图集、列表三种形态共用此结构。
type Media struct {
	Site        string    `json:"site"`
	Via         string    `json:"via,omitempty"` // 由后备工具解析时的工具名，如 yt-dlp
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Author      string    `json:"author,omitempty"`
	Description string    `json:"description,omitempty"`
	PageURL     string    `json:"page_url"`
	Thumbnail   string    `json:"thumbnail,omitempty"`
	Duration    Seconds   `json:"duration,omitempty"`
	Published   time.Time `json:"published,omitzero"`
	Live        bool      `json:"live,omitempty"`
	Formats     []Format  `json:"formats,omitempty"`
	// PartialFormats 表示站点这次没给出清晰度列表，Formats 可能缺少更高或更低的档位；重试可能拿到全部。
	PartialFormats bool              `json:"partial_formats,omitempty"`
	Images         []Image           `json:"images,omitempty"`
	Subtitles      []Subtitle        `json:"subtitles,omitempty"`
	Chapters       []Chapter         `json:"chapters,omitempty"`
	Entries        []Entry           `json:"entries,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	// File 是本地文件的绝对路径；非空时各步骤直接读它，Formats 只说明含有哪些流，字幕的 URL 由 download 解释。
	File string `json:"-"`
	// ImageSubtitles 是本地文件里以图片存储的字幕轨（蓝光 PGS、DVD VobSub）：读不出文字，只用于告知。
	ImageSubtitles []Subtitle `json:"image_subtitles,omitempty"`
}

// HeadersFor 合并 Media 级与 Format 级请求头，Format 优先。
// Seconds 是一段时长，JSON 中编码为秒数（精确到毫秒），便于脚本与 AI 直接读取。
type Seconds time.Duration

func (s Seconds) D() time.Duration { return time.Duration(s) }

func (s Seconds) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(time.Duration(s).Milliseconds())/1000, 'f', -1, 64), nil
}

func (s *Seconds) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return err
	}
	*s = Seconds(math.Round(f * float64(time.Second)))
	return nil
}

// IsList 报告 m 是否只是条目列表（播放列表、频道、多 P 合集），需逐条再解析。
func (m *Media) IsList() bool {
	return len(m.Formats) == 0 && len(m.Images) == 0 && len(m.Entries) > 0
}

func (m *Media) HeadersFor(f *Format) map[string]string {
	out := make(map[string]string, len(m.Headers)+len(f.Headers))
	for k, v := range m.Headers {
		out[k] = v
	}
	for k, v := range f.Headers {
		out[k] = v
	}
	return out
}
