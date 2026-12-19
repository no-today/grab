package download

import (
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestQuality(t *testing.T) {
	video := func(sides ...int) *media.Media {
		m := &media.Media{Formats: []media.Format{{ID: "audio", Kind: media.Audio}}}
		for _, h := range sides {
			m.Formats = append(m.Formats, media.Format{Kind: media.AV, Width: h * 16 / 9, Height: h})
		}
		return m
	}
	for _, c := range []struct {
		quality string
		sides   []int
		want    int
	}{
		{"high", []int{360, 2160, 1080}, 2160},
		{"medium", []int{360, 2160, 1080}, 1080},
		{"medium", []int{360, 720, 1080, 2160}, 1080},   // 偶数档取偏高
		{"medium", []int{720, 720, 720, 360, 480}, 480}, // 同档多条流只算一档
		{"low", []int{360, 2160, 1080}, 360},
		{"low", []int{1080}, 1080},
		{"1080", []int{360, 2160, 1080}, 1080},
		{"720p", []int{360, 2160, 1080}, 360}, // 没有这一档时向下取
		{"720", []int{2160, 1080}, 1080},      // 全都更高时取最低的
		{"medium", []int{0}, 0},               // 未标明尺寸也能选
	} {
		var q Quality
		if err := q.Set(c.quality); err != nil {
			t.Fatal(err)
		}
		p, err := Select(video(c.sides...), Spec{Quality: q})
		if err != nil || p.Video == nil || p.Video.Height != c.want {
			t.Errorf("%s of %v: got %+v err %v, want %d", c.quality, c.sides, p.Video, err, c.want)
		}
	}
	for _, bad := range []string{"", "0", "-1", "-2", "best", "72x"} {
		var q Quality
		if q.Set(bad) == nil {
			t.Errorf("%q accepted as %s", bad, q)
		}
	}
}
