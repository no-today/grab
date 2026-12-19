package download

import (
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestSelect(t *testing.T) {
	m := &media.Media{Formats: []media.Format{
		{ID: "18", Kind: media.AV, Height: 360, Protocol: media.HTTPS},
		{ID: "137", Kind: media.Video, Height: 1080, Protocol: media.HTTPS, Bitrate: 4000},
		{ID: "248", Kind: media.Video, Height: 1080, Protocol: media.HTTPS, Bitrate: 1500},
		{ID: "136", Kind: media.Video, Height: 720, Protocol: media.HTTPS},
		{ID: "140", Kind: media.Audio, Bitrate: 130, Protocol: media.HTTPS},
		{ID: "251-drc", Kind: media.Audio, Bitrate: 140, Protocol: media.HTTPS},
		{ID: "251-ja", Kind: media.Audio, Bitrate: 135, Default: true, Protocol: media.HTTPS, ACodec: "opus"},
		{ID: "140-ja", Kind: media.Audio, Bitrate: 128, Default: true, Protocol: media.HTTPS, ACodec: "mp4a.40.2"},
	}}
	cases := []struct {
		spec  Spec
		video string
		audio string
	}{
		{Spec{}, "137", "140-ja"},
		{Spec{Quality: 720}, "136", "140-ja"},
		{Spec{Quality: 360}, "18", ""},
		{Spec{AudioOnly: true}, "", "140-ja"},
		{Spec{Format: "248+140"}, "248", "140"},
		{Spec{Format: "18"}, "18", ""},
	}
	for _, c := range cases {
		p, err := Select(m, c.spec)
		if err != nil {
			t.Fatalf("%+v: %v", c.spec, err)
		}
		if id(p.Video) != c.video || id(p.Audio) != c.audio {
			t.Errorf("%+v: got %s+%s want %s+%s", c.spec, id(p.Video), id(p.Audio), c.video, c.audio)
		}
	}
	// 竖屏按短边算档位：1080x1920 属于 1080p。
	portrait := &media.Media{Formats: []media.Format{
		{ID: "1080p", Kind: media.AV, Width: 1080, Height: 1920, Protocol: media.HTTPS},
		{ID: "540p", Kind: media.AV, Width: 576, Height: 1024, Protocol: media.HTTPS},
	}}
	if p, err := Select(portrait, Spec{Quality: 1080}); err != nil || id(p.Video) != "1080p" {
		t.Errorf("portrait: got %s err %v", id(p.Video), err)
	}
	if p, _ := Select(portrait, Spec{Quality: 720}); id(p.Video) != "540p" {
		t.Errorf("portrait ≤720: got %s", id(p.Video))
	}
	if _, err := Select(m, Spec{Format: "nope"}); media.CodeOf(err) != media.ErrNotFound {
		t.Errorf("unknown id err = %v", err)
	}
}

func id(f *media.Format) string {
	if f == nil {
		return ""
	}
	return f.ID
}
