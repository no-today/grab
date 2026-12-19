// asr 模块的识别结果清理。
// whisper 在静音、音乐或口音段常陷入「终于终于终于……」式的重复输出：Collapse 把这类循环压回一次，
// 并报告发生位置，由调用方标记结果、提醒读者。FullWidth 把中文里的半角标点换成全角。
package asr

import (
	"slices"
	"strings"
	"unicode"

	"github.com/no-today/grab/internal/subtitle"
)

// 判定为循环的阈值：同一单元连续出现至少 loopMinRepeats 次，且重复部分至少 loopMinRunes 个字符。
// 「哈哈哈」「对对对」这类口语叠词低于阈值，不受影响。
const (
	loopMinRepeats = 4
	loopMinRunes   = 12
	// 相同文字的片段连续出现至少 segMinRepeats 次，合并为一段。
	segMinRepeats = 3
)

// Collapse 压缩片段内的重复单元与连续重复的片段，返回修复后的片段和被修复处的起始时间。
func Collapse(segs []subtitle.Segment) ([]subtitle.Segment, []subtitle.Segment) {
	var out, fixed []subtitle.Segment
	for i := 0; i < len(segs); {
		s := segs[i]
		text, changed := collapseText(s.Text)
		j := i + 1
		for j < len(segs) && segs[j].Text == s.Text {
			j++
		}
		if j-i >= segMinRepeats {
			s.End = segs[j-1].End
			changed = true
		} else {
			j = i + 1
		}
		s.Text = text
		out = append(out, s)
		if changed {
			fixed = append(fixed, s)
		}
		i = j
	}
	return out, fixed
}

// collapseText 由短到长尝试单元长度，把连续重复的单元保留一次。
func collapseText(s string) (string, bool) {
	r := []rune(s)
	changed := false
	for unit := 1; unit*loopMinRepeats <= len(r); unit++ {
		var out []rune
		for i := 0; i < len(r); {
			n := 1
			for i+(n+1)*unit <= len(r) && slices.Equal(r[i:i+unit], r[i+n*unit:i+(n+1)*unit]) {
				n++
			}
			if n >= loopMinRepeats && n*unit >= loopMinRunes {
				out = append(out, r[i:i+unit]...)
				i += n * unit
				changed = true
				continue
			}
			out = append(out, r[i])
			i++
		}
		r = out
	}
	return string(r), changed
}

// halfToFull 是中文语境下要换成全角的半角标点。
var halfToFull = map[rune]rune{',': '，', '?': '？', '!': '！', ':': '：', ';': '；'}

// FullWidth 把紧邻汉字（中间可隔空格）的半角标点换成全角，并去掉其后的空格；
// 数字与英文之间的标点（如 1,000、Hi, there）保持不变。
func FullWidth(segs []subtitle.Segment) []subtitle.Segment {
	out := slices.Clone(segs)
	for i := range out {
		r := []rune(out[i].Text)
		for j, c := range r {
			full, ok := halfToFull[c]
			if !ok {
				continue
			}
			if hanBeside(r, j, -1) || hanBeside(r, j, 1) {
				r[j] = full
			}
		}
		text := string(r)
		for _, full := range halfToFull {
			text = strings.ReplaceAll(text, string(full)+" ", string(full))
		}
		out[i].Text = strings.TrimSpace(text)
	}
	return out
}

// hanBeside 判断 r[j] 在 step 方向上越过空格后的第一个字是否为汉字。
func hanBeside(r []rune, j, step int) bool {
	for k := j + step; k >= 0 && k < len(r); k += step {
		if r[k] != ' ' {
			return unicode.Is(unicode.Han, r[k])
		}
	}
	return false
}
