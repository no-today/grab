// download 模块的文件命名器。
// 把 Media 元数据转成跨平台安全的文件名主干。
package download

import (
	"strings"
	"unicode/utf8"

	"github.com/no-today/grab/internal/media"
)

const maxStemBytes = 180 // 为扩展名与 .part 后缀预留余量，低于常见文件系统 255 字节上限

var unsafeChars = strings.NewReplacer(
	"/", "／", "\\", "＼", ":", "：", "*", "＊", "?", "？",
	"\"", "＂", "<", "＜", ">", "＞", "|", "｜", "\n", " ", "\r", " ", "\t", " ",
)

// FileName 返回 `标题 [ID]` 形式的文件名主干，不含扩展名。
func FileName(m *media.Media) string {
	title := strings.Join(strings.Fields(unsafeChars.Replace(m.Title)), " ") // 换行与连续空白折成一个空格
	title = strings.TrimLeft(title, ".")
	if title == "" {
		title = m.Site
	}
	suffix := ""
	if m.ID != "" {
		suffix = " [" + unsafeChars.Replace(m.ID) + "]"
	}
	limit := maxStemBytes - len(suffix)
	for len(title) > limit {
		_, size := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-size]
	}
	return strings.TrimSpace(title) + suffix
}

// Safe 把标识（站点名、ID 等）中的文件系统非法字符与控制字符替换为下划线，用作缓存或成品路径片段。
func Safe(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return '_'
		}
		return r
	}, s)
}
