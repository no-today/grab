// extractor 模块的章节解析：多个站点的作者在简介里以「0:00 开场」逐行列出章节，站点提取器共用此规则。
package extractor

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
)

// chapterLine 匹配行首（可带括号）的 m:ss 或 h:mm:ss，其后为标题。
var chapterLine = regexp.MustCompile(`^\s*[\[(]?((?:\d{1,2}:)?\d{1,2}:\d{2})[\])]?\s*[-–—:：|·.]?\s*(.+?)\s*$`)

// DescriptionChapters 从简介逐行读出章节。至少两条、首条从 0:00 开始、时刻严格递增且在时长内才算章节，
// 否则返回 nil，以免把正文中零散的时刻当成目录。dur 为 0 时不校验时长。
func DescriptionChapters(desc string, dur time.Duration) []media.Chapter {
	var out []media.Chapter
	for _, line := range strings.Split(desc, "\n") {
		m := chapterLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at := clock(m[1])
		if len(out) > 0 && at <= out[len(out)-1].Start.D() {
			return nil
		}
		if dur > 0 && at >= dur {
			return nil
		}
		out = append(out, media.Chapter{Start: media.Seconds(at), Title: m[2]})
	}
	if len(out) < 2 || out[0].Start != 0 {
		return nil
	}
	return out
}

func clock(s string) time.Duration {
	var secs int
	for _, p := range strings.Split(s, ":") {
		n, _ := strconv.Atoi(p)
		secs = secs*60 + n
	}
	return time.Duration(secs) * time.Second
}
