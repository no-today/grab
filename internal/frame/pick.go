// frame 模块的取流选择：抽帧只需略大于成品的画面，选够用的最小流，少传数据、快解码。
package frame

import (
	"cmp"
	"slices"
	"strings"

	"github.com/no-today/grab/internal/media"
)

// pick 选长边不小于 size 的最小视频流；都不够时取最大的。直链优先于清单，H.264 优先（解码最快）。
// 尺寸未知的流排在已知之后。
func pick(formats []media.Format, size int) (media.Format, bool) {
	var vs []media.Format
	for _, f := range formats {
		if f.Kind.Has(media.Video) && f.URL != "" {
			vs = append(vs, f)
		}
	}
	if len(vs) == 0 {
		return media.Format{}, false
	}
	long := func(f media.Format) int { return max(f.Width, f.Height) }
	enough := func(f media.Format) bool { return long(f) >= size }
	slices.SortStableFunc(vs, func(a, b media.Format) int {
		return cmp.Or(
			boolRank(a.Protocol == media.HTTPS, b.Protocol == media.HTTPS),
			boolRank(long(a) > 0, long(b) > 0),
			boolRank(enough(a), enough(b)),
			sizeRank(a, b, long, enough),
			boolRank(strings.HasPrefix(a.VCodec, "avc"), strings.HasPrefix(b.VCodec, "avc")),
			cmp.Compare(a.Bitrate, b.Bitrate),
		)
	})
	return vs[0], true
}

// boolRank 让取真者排前。
func boolRank(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// sizeRank：够大的流里小者优先，不够大的流里大者优先。
func sizeRank(a, b media.Format, long func(media.Format) int, enough func(media.Format) bool) int {
	if enough(a) {
		return cmp.Compare(long(a), long(b))
	}
	return cmp.Compare(long(b), long(a))
}
