package douyin

import "testing"

func TestFromAweme(t *testing.T) {
	video := map[string]any{"aweme_id": "7", "desc": " t ", "author": map[string]any{"nickname": "n"},
		"video": map[string]any{"duration": float64(5000), "play_addr": map[string]any{"uri": "v0abc"},
			"bit_rate": []any{map[string]any{"gear_name": "1080", "is_h265": float64(1),
				"play_addr": map[string]any{"url_list": []any{"https://x/playwm/?a"}, "height": float64(1080)}},
				map[string]any{"gear_name": "1080", "play_addr": map[string]any{"url_list": []any{"https://y/play/?b"}}}}}}
	m, err := fromAweme(video)
	if err != nil || len(m.Formats) != 2 || m.PartialFormats || m.Title != "t" {
		t.Fatalf("m=%+v err=%v", m, err)
	}
	if m.Formats[1].URL != "https://x/play/?a" || m.Formats[1].VCodec != "hvc1" {
		t.Errorf("bit_rate format = %+v", m.Formats[1])
	}
	note := map[string]any{"aweme_id": "8", "images": []any{map[string]any{"url_list": []any{"https://i/1.webp", "https://i/1.jpg"}}},
		"video": map[string]any{"play_addr": map[string]any{"uri": "https://m/a.mp3"}}}
	m, err = fromAweme(note)
	if err != nil || len(m.Images) != 1 || len(m.Formats) != 0 || m.Images[0].URL != "https://i/1.jpg" {
		t.Fatalf("note m=%+v err=%v", m, err)
	}
}

// 详情接口不返回 bit_rate 时只剩 play，它最高 1080p，不能按原片标成 4K。
func TestPlaySizeIsCapped(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{
		{3840, 2160, 1920, 1080},
		{2160, 3840, 1080, 1920},
		{1280, 720, 1280, 720},
		{0, 0, 0, 0},
	} {
		m, err := fromAweme(map[string]any{"aweme_id": "9", "video": map[string]any{
			"width": float64(c.w), "height": float64(c.h), "play_addr": map[string]any{"uri": "v0abc"}}})
		if err != nil || len(m.Formats) != 1 || !m.PartialFormats {
			t.Fatalf("%dx%d: m=%+v err=%v", c.w, c.h, m, err)
		}
		if f := m.Formats[0]; f.Width != c.wantW || f.Height != c.wantH {
			t.Errorf("%dx%d: got %dx%d want %dx%d", c.w, c.h, f.Width, f.Height, c.wantW, c.wantH)
		}
	}
}
