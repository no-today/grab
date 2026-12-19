// ASS/SSA 字幕的读取：只取对白文字，舍去排版、绘图与逐字卡拉 OK 特效。
package subtitle

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/no-today/grab/internal/media"
)

// assFields 是没有 Format 行时的字段顺序，也是 mkv 内嵌 ASS 的顺序。
var assFields = []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}

var (
	assTags    = regexp.MustCompile(`\{[^}]*\}`)
	assDrawing = regexp.MustCompile(`\\p[1-9]`)
	assMoved   = regexp.MustCompile(`\\(pos|move|t)\(`)
	assBreaks  = strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ")
)

func parseASS(body string) []Segment {
	fields := assFields
	events := false
	var out []Segment
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			events = strings.EqualFold(line, "[Events]")
			continue
		}
		key, rest, _ := strings.Cut(line, ":")
		switch {
		case events && key == "Format":
			fields = strings.Split(strings.ToLower(strings.ReplaceAll(rest, " ", "")), ",")
		case key == "Dialogue":
			out = append(out, dialogue(fields, rest)...)
		}
	}
	// 文件常按样式而非时间排列。
	slices.SortStableFunc(out, func(a, b Segment) int { return cmp.Compare(a.Start, b.Start) })
	return mergeLayers(out)
}

// dialogue 读出一行对白，每个换行各成一段；特效行返回空。
func dialogue(fields []string, line string) []Segment {
	values := strings.SplitN(line, ",", len(fields))
	if len(values) < len(fields) {
		return nil
	}
	get := func(name string) string {
		if i := slices.Index(fields, name); i >= 0 {
			return strings.TrimSpace(values[i])
		}
		return ""
	}
	raw := get("text")
	if strings.EqualFold(get("effect"), "fx") || assDrawing.MatchString(raw) {
		return nil
	}
	text := strings.TrimSpace(assBreaks.Replace(assTags.ReplaceAllString(raw, "")))
	if utf8.RuneCountInString(text) == 1 && assMoved.MatchString(raw) {
		return nil // 逐字定位的卡拉 OK
	}
	start, end := media.Seconds(parseClock(get("start"))), media.Seconds(parseClock(get("end")))
	var out []Segment
	for l := range strings.SplitSeq(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, Segment{Start: start, End: end, Text: l})
		}
	}
	return out
}

// mergeLayers 合并时间相接的同文行：描边、模糊常把一句叠成几层，动态招牌则逐帧重复。
func mergeLayers(segs []Segment) []Segment {
	last := map[string]int{}
	out := segs[:0]
	for _, s := range segs {
		if i, ok := last[s.Text]; ok && s.Start <= out[i].End {
			out[i].End = max(out[i].End, s.End)
			continue
		}
		last[s.Text] = len(out)
		out = append(out, s)
	}
	return out
}
