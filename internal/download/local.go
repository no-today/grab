// 把本地音视频文件当作一条 Media，供 text 复用字幕与语音识别流程，不经站点解析。
// 字幕取自旁边的同名字幕文件与文件内嵌的文字轨；流与字幕信息读自 ffmpeg 的探测输出。
// mkv 的内嵌轨先凭索引直接取，没有索引才由 ffmpeg 读完整个文件。
package download

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/no-today/grab/internal/matroska"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

// LocalSite 是本地文件在输出与缓存路径中的站点名。
const LocalSite = "file"

// embeddedPrefix 标记内嵌字幕轨的 URL，其后为它在全部字幕轨中的序号。
const embeddedPrefix = "embedded:"

// Local 探测 path 并产出 Media；不是音视频文件时报 unsupported。
func (d *Downloader) Local(ctx context.Context, path string) (*media.Media, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	ff, err := findFFmpeg(d.FFmpeg)
	if err != nil {
		return nil, err
	}
	id, err := FileID(abs)
	if err != nil {
		return nil, err
	}
	m := &media.Media{Site: LocalSite, ID: id, Title: stem(abs), PageURL: abs, File: abs}
	readProbe(ff.probe(ctx, abs), m)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrUnsupported, "", "%s is not a video or audio file", path)
	}
	m.Formats[0].Ext = strings.TrimPrefix(filepath.Ext(abs), ".")
	m.Subtitles = append(sidecars(abs), m.Subtitles...)
	return m, nil
}

// FileID 由大小与首、中、尾各 1 MiB 内容得出，改名或移动后不变，缓存仍然有效。
func FileID(path string) (string, error) {
	const part = 1 << 20
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	h := sha1.New()
	fmt.Fprintf(h, "%d|", st.Size())
	for _, at := range []int64{0, st.Size() / 2, max(0, st.Size()-part)} {
		if _, err := io.Copy(h, io.NewSectionReader(f, at, part)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:6]), nil
}

// Embedded 报告 s 是否取自文件内嵌的字幕轨：这类轨不标明是人工还是自动生成。
func Embedded(s media.Subtitle) bool { return strings.HasPrefix(s.URL, embeddedPrefix) }

var (
	probeDuration = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)
	probeStream   = regexp.MustCompile(`^\s*Stream #0:\d+(?:\[\w+\])?(?:\((\w+)\))?: (\w+): (\w+)(.*)$`)
	probeTitle    = regexp.MustCompile(`^\s+title\s*: (.+)$`)
	probeSize     = regexp.MustCompile(`\b(\d{2,5})x(\d{2,5})\b`)
	// textSubs 是以文字存储的字幕编码，其余（蓝光 PGS、DVD VobSub）是图片。
	textSubs = []string{"mov_text", "subrip", "srt", "webvtt", "ass", "ssa", "text"}
)

// ParseDuration 从 ffmpeg -i 的探测输出读取时长；读不到时返回 0。
func ParseDuration(out string) time.Duration {
	d := probeDuration.FindStringSubmatch(out)
	if d == nil {
		return 0
	}
	h, _ := strconv.Atoi(d[1])
	mi, _ := strconv.Atoi(d[2])
	sec, _ := strconv.ParseFloat(d[3], 64)
	return time.Duration((float64(h*3600+mi*60) + sec) * float64(time.Second))
}

// readProbe 把 ffmpeg -i 的输出读进 m：时长、流、内嵌字幕轨（文字与图片分开）。没有音视频流时 Formats 留空。
func readProbe(out string, m *media.Media) {
	if dur := ParseDuration(out); dur > 0 {
		m.Duration = media.Seconds(dur)
	}
	file := media.Format{ID: LocalSite}
	var tracks []embeddedTrack
	var open *embeddedTrack // 紧随其后的 title 行属于它
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		s := probeStream.FindStringSubmatch(line)
		if s == nil {
			if t := probeTitle.FindStringSubmatch(line); t != nil && open != nil {
				open.title = strings.TrimSpace(t[1])
			}
			continue
		}
		open = nil
		switch s[2] {
		case "Video":
			if strings.Contains(s[4], "(attached pic)") {
				continue // 音频封面
			}
			file.Kind |= media.Video
			if wh := probeSize.FindStringSubmatch(s[4]); wh != nil && file.Width == 0 {
				file.Width, _ = strconv.Atoi(wh[1])
				file.Height, _ = strconv.Atoi(wh[2])
			}
		case "Audio":
			file.Kind |= media.Audio
		case "Subtitle":
			tracks = append(tracks, embeddedTrack{
				index: len(tracks), lang: shortLang(s[1]), image: !slices.Contains(textSubs, s[3]), ass: s[3] == "ass" || s[3] == "ssa",
				forced: strings.Contains(s[4], "(forced)"), impaired: strings.Contains(s[4], "(hearing impaired)"),
			})
			open = &tracks[len(tracks)-1]
		}
	}
	if file.Kind != 0 {
		m.Formats = []media.Format{file}
	}
	// 只翻译外语对白的 forced 轨排到最后，同语言时不会被默认选中。
	slices.SortStableFunc(tracks, func(a, b embeddedTrack) int { return boolScore(a.partial()) - boolScore(b.partial()) })
	for _, t := range tracks {
		if t.image {
			m.ImageSubtitles = append(m.ImageSubtitles, t.subtitle())
		} else {
			m.Subtitles = append(m.Subtitles, t.subtitle())
		}
	}
}

// embeddedTrack 是文件内嵌的一条字幕轨；index 是它在全部字幕轨中的序号。
type embeddedTrack struct {
	index                        int
	lang, title                  string
	image, ass, forced, impaired bool
}

func (t embeddedTrack) partial() bool {
	return t.forced || strings.Contains(strings.ToLower(t.title), "forced")
}

func (t embeddedTrack) subtitle() media.Subtitle {
	name := t.title
	mark := func(on bool, label string) {
		if on && !strings.Contains(strings.ToLower(name), strings.ToLower(label)) {
			name = strings.TrimSpace(name + " [" + label + "]")
		}
	}
	mark(t.forced, "forced")
	mark(t.impaired, "SDH")
	s := media.Subtitle{Lang: cmp.Or(t.lang, labelLang(t.title)), Name: name, Forced: t.partial()}
	if !t.image {
		s.URL, s.Ext = embeddedPrefix+strconv.Itoa(t.index), "srt"
		if t.ass {
			s.Ext = "ass"
		}
	}
	return s
}

// iso639Terms 是 iso639 之外的另一套三字母码（ISO 639-2/T），mkv 与部分工具使用。
var iso639Terms = map[string]string{"deu": "de", "fra": "fr", "zho": "zh"}

// shortLang 把文件里的三字母语言码转成两字母码；und 表示未标注，其余未收录的原样返回。
func shortLang(code string) string {
	if code == "und" {
		return ""
	}
	if short, ok := iso639Terms[code]; ok {
		return short
	}
	for short, long := range iso639 {
		if long == code {
			return short
		}
	}
	return code
}

var sidecarLang = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]+)*$`)

// sidecarExts 是当作字幕读取的外挂文件扩展名。
var sidecarExts = []string{"srt", "vtt", "ass", "ssa"}

// chinese 是字幕组惯用的中文简繁标注。
var chinese = map[string]string{
	"sc": "zh-Hans", "chs": "zh-Hans", "gb": "zh-Hans", "简体": "zh-Hans", "简中": "zh-Hans", "简体中文": "zh-Hans",
	"tc": "zh-Hant", "cht": "zh-Hant", "big5": "zh-Hant", "繁体": "zh-Hant", "繁體": "zh-Hant", "繁中": "zh-Hant", "繁体中文": "zh-Hant", "繁體中文": "zh-Hant",
}

// labelLang 从「chs」「简体」「cht&jpn」这类标注读出语言，双语取前一种；不认识为空串。
func labelLang(label string) string {
	first, _, _ := strings.Cut(strings.ToLower(label), "&")
	return chinese[strings.TrimSpace(first)]
}

// sidecars 找出与 path 同目录的「主干[.语言][.auto].扩展名」字幕，命名规则与下载字幕一致，另认中文简繁标注。
func sidecars(path string) []media.Subtitle {
	entries, _ := os.ReadDir(filepath.Dir(path))
	var out []media.Subtitle
	for _, e := range entries {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(e.Name()), "."))
		rest, ok := strings.CutPrefix(stem(e.Name()), stem(path))
		if e.IsDir() || !ok || !slices.Contains(sidecarExts, ext) {
			continue
		}
		rest, auto := strings.CutSuffix(rest, ".auto")
		label, dotted := strings.CutPrefix(rest, ".")
		lang := labelLang(label)
		if lang == "" && sidecarLang.MatchString(label) {
			lang = label
		}
		if rest != "" && (!dotted || lang == "") {
			continue // 其他文件的字幕，如「讲座 2.srt」之于「讲座.mp4」
		}
		out = append(out, media.Subtitle{Lang: lang, Auto: auto, URL: filepath.Join(filepath.Dir(path), e.Name()), Ext: ext})
	}
	return out
}

// localSubtitle 读出本地文件的一条字幕，正文格式见 s.Ext。
func (d *Downloader) localSubtitle(ctx context.Context, m *media.Media, s media.Subtitle) (string, error) {
	if index, ok := strings.CutPrefix(s.URL, embeddedPrefix); ok {
		n, err := strconv.Atoi(index)
		if err != nil {
			return "", err
		}
		return d.embeddedText(ctx, m, n, s.Ext)
	}
	raw, err := os.ReadFile(s.URL)
	if err != nil {
		return "", err
	}
	text, ok := subtitle.Decode(raw)
	if !ok {
		return "", media.Errorf(media.ErrUnsupported, "", "cannot tell the text encoding of %s; save it as UTF-8, or ignore subtitles with --speech", s.URL)
	}
	return text, nil
}

// embeddedText 取出第 n 条内嵌字幕轨：凭 mkv 索引只读字幕所在的几 MB；不行则由 ffmpeg 读完整个文件。
func (d *Downloader) embeddedText(ctx context.Context, m *media.Media, n int, ext string) (string, error) {
	f, err := os.Open(m.File)
	if err != nil {
		return "", err
	}
	defer f.Close()
	begin := sync.OnceValue(func() func(int) { return d.percent("read subtitles") }) // 索引可用才算开始
	cues, err := matroska.Subtitle(ctx, f, n, func(done, total int) { begin()(100 * done / total) })
	if err == nil {
		return cueText(cues, ext), nil
	}
	if !errors.Is(err, matroska.ErrNoIndex) {
		return "", err
	}
	ff, err := findFFmpeg(d.FFmpeg)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "grab-subtitle-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "track."+ext)
	if err := ff.runReporting(ctx, m.Duration.D(), d.timed("read subtitles from the whole file", m.Duration.D()), "-i", m.File, "-map", fmt.Sprintf("0:s:%d", n), "-f", ext, out); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(out)
	return string(raw), err
}

// cueText 把取出的字幕写成 ext 格式的正文，交给与字幕文件相同的解析。
func cueText(cues []matroska.Cue, ext string) string {
	if ext == "ass" {
		var b strings.Builder
		for _, c := range cues {
			// 轨内字段为 ReadOrder, Layer, Style…，文件里则是 Layer, Start, End, Style…
			_, rest, _ := strings.Cut(c.Text, ",")
			layer, rest, _ := strings.Cut(rest, ",")
			fmt.Fprintf(&b, "Dialogue: %s,%s,%s,%s\n", layer, assClock(c.Start), assClock(c.End), strings.NewReplacer("\r", "", "\n", `\N`).Replace(rest))
		}
		return b.String()
	}
	segs := make([]subtitle.Segment, len(cues))
	for i, c := range cues {
		segs[i] = subtitle.Segment{Start: media.Seconds(c.Start), End: media.Seconds(c.End), Text: strings.TrimSpace(c.Text)}
	}
	return subtitle.SRT(segs)
}

func assClock(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func stem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}
