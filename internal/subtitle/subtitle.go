// subtitle 模块的格式层。
// 把 vtt、srt、ass、bcc（B 站 JSON）解析为带时间的文字片段，并渲染为 srt 或纯文本；不做网络与文件读写。
package subtitle

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
	"unicode"
	"unicode/utf8"
)

// Segment 是一段带起止时间的文字。
type Segment struct {
	Start media.Seconds `json:"start"`
	End   media.Seconds `json:"end"`
	Text  string        `json:"text"`
}

var (
	tagRe   = regexp.MustCompile(`<[^>]*>`)
	cueTime = regexp.MustCompile(`^\s*((?:\d+:)?\d{1,2}:\d{2}[.,]\d{1,3})\s+-->\s+((?:\d+:)?\d{1,2}:\d{2}[.,]\d{1,3})`)
)

// Parse 按 ext（vtt、srt、ass、ssa、bcc）解析字幕正文。
// 滚动式字幕（YouTube 自动字幕每条重复上一行）逐行去重：与上一条已输出的行相同即跳过。
func Parse(body, ext string) ([]Segment, error) {
	switch ext {
	case "bcc":
		return parseBCC(body)
	case "vtt", "srt":
		return parseCues(body), nil
	case "ass", "ssa":
		return parseASS(body), nil
	default:
		return nil, fmt.Errorf("unknown subtitle format %q", ext)
	}
}

func parseCues(body string) []Segment {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	var out []Segment
	last := ""
	for block := range strings.SplitSeq(body, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		at := -1
		for i, l := range lines {
			if cueTime.MatchString(l) {
				at = i
				break
			}
		}
		if at < 0 {
			continue // WEBVTT 头、NOTE、STYLE 与序号块
		}
		m := cueTime.FindStringSubmatch(lines[at])
		start, end := parseClock(m[1]), parseClock(m[2])
		for _, l := range lines[at+1:] {
			text := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(l, "")))
			if text == "" || text == last {
				continue
			}
			last = text
			out = append(out, Segment{Start: media.Seconds(start), End: media.Seconds(end), Text: text})
		}
	}
	return out
}

// parseClock 解析 hh:mm:ss.mmm 与 mm:ss.mmm（毫秒分隔符可为逗号）。
func parseClock(s string) time.Duration {
	parts := strings.Split(strings.ReplaceAll(s, ",", "."), ":")
	sec, _ := strconv.ParseFloat(parts[len(parts)-1], 64)
	var whole int64
	for _, p := range parts[:len(parts)-1] {
		n, _ := strconv.ParseInt(p, 10, 64)
		whole = whole*60 + n
	}
	return time.Duration(whole*60)*time.Second + seconds(sec)
}

func parseBCC(body string) ([]Segment, error) {
	var doc struct {
		Body []struct {
			From    float64 `json:"from"`
			To      float64 `json:"to"`
			Content string  `json:"content"`
		} `json:"body"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		return nil, err
	}
	out := make([]Segment, 0, len(doc.Body))
	for _, c := range doc.Body {
		out = append(out, Segment{Start: media.Seconds(seconds(c.From)), End: media.Seconds(seconds(c.To)), Text: strings.TrimSpace(c.Content)})
	}
	return out, nil
}

func seconds(f float64) time.Duration { return time.Duration(f*1000+0.5) * time.Millisecond }

// SRT 渲染为 SubRip 文本。
func SRT(segs []Segment) string {
	var b strings.Builder
	for i, s := range segs {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, srtClock(s.Start.D()), srtClock(s.End.D()), s.Text)
	}
	return b.String()
}

// Text 渲染为纯文本，每段一行，timestamps 为真时段首加 [hh:mm:ss]；有段内换行时段与段之间空一行。
func Text(segs []Segment, timestamps bool) string {
	apart := slices.ContainsFunc(segs, func(s Segment) bool { return strings.Contains(s.Text, "\n") })
	var b strings.Builder
	for i, s := range segs {
		if apart && i > 0 {
			b.WriteByte('\n')
		}
		if timestamps {
			b.WriteString("[" + Clock(s.Start.D()) + "] ")
		}
		b.WriteString(s.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// Clock 以 hh:mm:ss 表示时刻。
func Clock(d time.Duration) string {
	s := int64(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

func srtClock(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

// soundTag 匹配字幕与语音识别里描述声音而非话语的标注：[Music]、*music*、（音乐）、【掌声】。
var soundTag = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|（[^）]*）|【[^】]*】|\*[^*]*\*`)

// DropSounds 去掉只有声音标注（含 ♪ 等音符）、没有话语的片段，使纯音乐段落按无口播计。
// 歌词（「♪ 歌词 ♪」）与夹在话语中的标注保留。
func DropSounds(segs []Segment) []Segment {
	out := make([]Segment, 0, len(segs))
	for _, s := range segs {
		if hasWords(soundTag.ReplaceAllString(s.Text, "")) {
			out = append(out, s)
		}
	}
	return out
}

func hasWords(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// QuietGap 是视为「无口播」的最短间隔：字幕或识别片段之间空出这么久，画面多半在独自表达。
const QuietGap = 20 * time.Second

// Span 是一段时间区间。
type Span struct {
	Start media.Seconds `json:"start"`
	End   media.Seconds `json:"end"`
}

// Quiet 找出片段之间、开头与结尾不短于 QuietGap 的无文字区间；dur 为 0 时不检查结尾。
func Quiet(segs []Segment, dur time.Duration) []Span {
	var out []Span
	at := time.Duration(0)
	for _, s := range segs {
		if s.Start.D()-at >= QuietGap {
			out = append(out, Span{media.Seconds(at), s.Start})
		}
		at = max(at, s.End.D())
	}
	if dur > 0 && dur-at >= QuietGap {
		out = append(out, Span{media.Seconds(at), media.Seconds(dur)})
	}
	return out
}

// 段落的时间跨度：达到 paraMin 且片段以句末标点结尾时断段，达到 paraMax 时无论标点一律断段；停顿达到 paraPause 也断段。
const (
	paraMin   = 20 * time.Second
	paraMax   = 45 * time.Second
	paraPause = 5 * time.Second
)

// Paragraphs 把相邻片段并成段落，减少碎句与重复的时间前缀；段落取首个片段的起点与末个片段的终点。
// 多数片段没有标点的中日韩字幕（常见于影视对白）靠换行断句，段内保留换行；其余连成一行。
func Paragraphs(segs []Segment) []Segment {
	lines := unpunctuated(segs)
	var out []Segment
	for _, s := range segs {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		if n := len(out); n > 0 {
			p := &out[n-1]
			span := p.End.D() - p.Start.D()
			pause := s.Start.D()-p.End.D() >= paraPause
			if !pause && span < paraMax && !(span >= paraMin && sentenceEnd(p.Text)) {
				if lines {
					p.Text += "\n" + text
				} else {
					p.Text = join(p.Text, text)
				}
				p.End = max(p.End, s.End)
				continue
			}
		}
		out = append(out, Segment{Start: s.Start, End: s.End, Text: text})
	}
	return out
}

// unpunctuated 报告这是否为不写标点的中日韩字幕：过半片段是中日韩文字，且以标点收尾的不到三成。
func unpunctuated(segs []Segment) bool {
	asian, ended := 0, 0
	for _, s := range segs {
		r, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(s.Text))
		if strings.ContainsFunc(s.Text, func(r rune) bool { return unspaced(r) || unicode.Is(unicode.Hangul, r) }) {
			asian++
		}
		if unicode.IsPunct(r) {
			ended++
		}
	}
	return 2*asian > len(segs) && 10*ended < 3*len(segs)
}

// sentenceEnd 判断文字是否以句末标点收尾，忽略其后的引号与括号。
func sentenceEnd(s string) bool {
	s = strings.TrimRight(s, `"'”’」』)）]】 `)
	r, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune("。！？!?….", r)
}

// join 拼接两段文字：两侧都是不以空格分词的文字（汉字、假名、全角标点）时直接相连，否则以空格分隔。
func join(a, b string) string {
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	if unspaced(last) && unspaced(first) {
		return a + b
	}
	return a + " " + b
}

// unspaced 报告 r 是否属于不以空格分词的文字，含中文引号、省略号与破折号。
func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFFEF || strings.ContainsRune("“”‘’…—ー·", r)
}
