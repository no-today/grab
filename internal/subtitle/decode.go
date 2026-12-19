// 字幕文件的编码识别。老字幕多为 UTF-16、GBK、Big5 或韩日文本地编码，且文件里不注明。
package subtitle

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

// legacy 列出候选的本地编码与该语言最常用的字：用对编码时这些字占两成以上，用错时几乎不出现。
var legacy = []struct {
	enc    encoding.Encoding
	common string
}{
	{simplifiedchinese.GB18030, "的一是不了我你在他有这个们来到说么就没好"},
	{traditionalchinese.Big5, "的一是不了我你在他有這個們來到說麼就沒好"},
	{korean.EUCKR, "이다는을가에하고의은지도나로어아그사해리"},
	{japanese.ShiftJIS, "のにはてをがたでいとるしなかっれんもさま"},
}

// minCommon 是认定一种编码所需的常用字占比。
const minCommon = 0.08

// Decode 把字幕文件的原始字节转成 UTF-8；认不出编码时 ok 为 false。
func Decode(raw []byte) (text string, ok bool) {
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) || bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(raw)
		return string(out), err == nil
	}
	if utf8.Valid(raw) {
		return strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), true
	}
	best := minCommon
	for _, c := range legacy {
		out, err := c.enc.NewDecoder().Bytes(raw)
		if err != nil {
			continue
		}
		if s := commonShare(string(out), c.common); s > best {
			text, ok, best = string(out), true, s
		}
	}
	return text, ok
}

// commonShare 是 common 中的字在全部非 ASCII 字符里的占比；解码失败的字符计入分母。
func commonShare(s, common string) float64 {
	hit, total := 0, 0
	for _, r := range s {
		if r < utf8.RuneSelf {
			continue
		}
		total++
		if strings.ContainsRune(common, r) {
			hit++
		}
	}
	return float64(hit) / float64(max(total, 1))
}
