// 画质意图：高、中、低三档按每条视频实有的清晰度取，也可指定具体清晰度。
// 命令行旗标与配置文件直接写入 Quality，Select 把它换算成短边上限。
package download

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/no-today/grab/internal/media"
)

// Quality 为正数时是具体清晰度，如 720；其余取下列三档。零值是 High。
type Quality int

const (
	High   Quality = 0  // 该视频最高的清晰度
	Medium Quality = -1 // 居中的清晰度，档数为偶数时取偏高的一档
	Low    Quality = -2 // 该视频最低的清晰度
)

var qualityNames = map[Quality]string{High: "high", Medium: "medium", Low: "low"}

func (q Quality) String() string {
	if name, ok := qualityNames[q]; ok {
		return name
	}
	return strconv.Itoa(int(q))
}

// Set 与 Type 使 Quality 可直接用作命令行旗标。
func (q *Quality) Set(s string) error {
	s = strings.ToLower(strings.TrimSpace(s))
	for v, name := range qualityNames {
		if s == name {
			*q = v
			return nil
		}
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "p"))
	if err != nil || n <= 0 {
		return fmt.Errorf("use high, medium, low or a number such as 720")
	}
	*q = Quality(n)
	return nil
}

func (q *Quality) Type() string { return "quality" }

// maxSide 返回 q 在这些流里对应的短边上限，0 表示不限。
// 指定的清晰度低于最低档时取最低档：有视频可下时不因画质偏好而失败。
func (q Quality) maxSide(fs []media.Format) int {
	tiers := Heights(fs)
	if q == High || len(tiers) == 0 {
		return 0
	}
	lowest := tiers[len(tiers)-1]
	switch q {
	case Medium:
		return tiers[(len(tiers)-1)/2]
	case Low:
		return lowest
	}
	return max(int(q), lowest)
}

// Heights 列出视频流的清晰度档位，从高到低，去重；未标明尺寸的流不计。
func Heights(fs []media.Format) []int {
	var out []int
	for _, f := range fs {
		if h := shortSide(f); f.Kind.Has(media.Video) && h > 0 {
			out = append(out, h)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return slices.Compact(out)
}

// shortSide 是画面短边，即清晰度档位：横屏 1920x1080 与竖屏 1080x1920 都是 1080p。缺宽度时取高度。
func shortSide(f media.Format) int {
	if f.Width > 0 && f.Width < f.Height {
		return f.Width
	}
	return f.Height
}
