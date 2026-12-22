package ytdlp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/no-today/grab/internal/media"
)

func parse(t *testing.T, raw string) (*media.Media, error) {
	t.Helper()
	var in info
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	return in.media()
}

func TestConvertVideo(t *testing.T) {
	m, err := parse(t, `{"id":"a1","title":"T","channel":"C","extractor_key":"Vimeo","webpage_url":"https://v.com/a1",
		"duration":61.5,"timestamp":1600000000,"language":"ja","chapters":[{"start_time":0,"title":"Intro"}],
		"formats":[
		 {"format_id":"sb","protocol":"mhtml","url":"https://x/sb","vcodec":"none","acodec":"none"},
		 {"format_id":"drm","protocol":"https","url":"https://x/d","vcodec":"avc1","has_drm":true},
		 {"format_id":"140","protocol":"https","url":"https://x/a","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","tbr":129.5,"language":"ja","language_preference":10,"filesize":null},
		 {"format_id":"140-en","protocol":"https","url":"https://x/b","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","language":"en","language_preference":-1},
		 {"format_id":"233","protocol":"m3u8_native","url":"https://x/c.m3u8","ext":"mp4","resolution":"audio only"},
		 {"format_id":"137","protocol":"https","url":"https://x/v","ext":"mp4","vcodec":"avc1","acodec":"none","width":1920,"height":1080,
		  "http_headers":{"User-Agent":"UA"},"cookies":"sid=\"q\"; Domain=.x; Path=/; Secure; Expires=99; tok=z; Domain=.x; Path=/"},
		 {"format_id":"http","protocol":"https","url":"https://x/m","ext":"mp4"},
		 {"format_id":"seg","protocol":"http_dash_segments","url":"https://x/s","manifest_url":"https://x/s.mpd","vcodec":"avc1"}],
		"subtitles":{"live_chat":[{"url":"https://x/l","ext":"json"}],"en":[{"url":"https://x/e.json","ext":"json3"},{"url":"https://x/e.vtt","ext":"vtt"}]},
		"automatic_captions":{"ja-orig":[{"url":"https://x/j.vtt","ext":"vtt"}],"ja":[{"url":"https://x/t.vtt","ext":"vtt"}],"fr":[{"url":"https://x/f.vtt","ext":"vtt"}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]media.Kind{}
	for _, f := range m.Formats {
		kinds[f.ID] = f.Kind
	}
	want := map[string]media.Kind{"140": media.Audio, "140-en": media.Audio, "233": media.Audio, "137": media.Video, "http": media.AV}
	if len(kinds) != len(want) {
		t.Errorf("formats = %v", kinds)
	}
	for id, k := range want {
		if kinds[id] != k {
			t.Errorf("%s kind = %v, want %v", id, kinds[id], k)
		}
	}
	if a := m.Formats[0]; !a.Default || a.Bitrate != 129500 || m.Formats[1].Default {
		t.Errorf("audio = %+v", a)
	}
	if h := m.Formats[3].Headers; h["Cookie"] != "sid=q; tok=z" || h["User-Agent"] != "UA" {
		t.Errorf("headers = %v", h)
	}
	if len(m.Subtitles) != 2 || m.Subtitles[0].URL != "https://x/e.vtt" || m.Subtitles[1].Lang != "ja" || !m.Subtitles[1].Auto || m.Subtitles[1].URL != "https://x/j.vtt" {
		t.Errorf("subtitles = %+v", m.Subtitles)
	}
	if m.Author != "C" || m.Site != "Vimeo" || m.Published.Year() != 2020 || len(m.Chapters) != 1 {
		t.Errorf("media = %+v", m)
	}
}

func TestConvertDASHOnly(t *testing.T) {
	m, err := parse(t, `{"id":"a","formats":[{"format_id":"1","protocol":"http_dash_segments","manifest_url":"https://x/s.mpd","vcodec":"avc1"}]}`)
	if err != nil || len(m.Formats) != 1 || m.Formats[0].Protocol != media.DASH || m.Formats[0].URL != "https://x/s.mpd" {
		t.Errorf("got %+v err %v", m, err)
	}
	if _, err := parse(t, `{"id":"a","formats":[]}`); media.CodeOf(err) != media.ErrUnsupported {
		t.Errorf("no formats: %v", err)
	}
}

// 列表里指向自身的条目会造成无限展开，必须丢弃。
func TestConvertList(t *testing.T) {
	m, err := parse(t, `{"_type":"playlist","webpage_url":"https://v.com/l","entries":[{"url":"https://v.com/1","title":"A"},{"url":"https://v.com/l"},{"url":"bare-id"}]}`)
	if err != nil || !m.IsList() || len(m.Entries) != 1 || m.Entries[0].Title != "A" {
		t.Errorf("got %+v err %v", m, err)
	}
}

func fake(t *testing.T, script string) *Tool {
	t.Helper()
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvOverride, p)
	return Detect("socks5://p:1")
}

func TestRun(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	tool := fake(t, `echo "$@" > `+log+`; echo '{"id":"a","formats":[{"format_id":"1","protocol":"https","url":"https://x/1"}]}'`)
	m, err := tool.Extract(t.Context(), "https://v.com/1", 3)
	if err != nil || m.ID != "a" {
		t.Fatalf("got %+v err %v", m, err)
	}
	args, _ := os.ReadFile(log)
	for _, want := range []string{"--ignore-config", "--playlist-end 3", "--proxy socks5://p:1", "-- https://v.com/1"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if strings.Contains(string(args), "cookies") {
		t.Errorf("sign-in must stay with grab: %s", args)
	}
}

func TestRunErrors(t *testing.T) {
	_, err := fake(t, `echo "ERROR: Unsupported URL: x" >&2; exit 1`).Extract(t.Context(), "https://v.com", 0)
	if media.CodeOf(err) != media.ErrUnsupported {
		t.Errorf("unsupported: %v", err)
	}
	_, err = fake(t, `echo "ERROR: [v] 1: Broken; please report this issue on GitHub" >&2; exit 1`).Extract(t.Context(), "https://v.com", 0)
	if err == nil || err.Error() != "[v] 1: Broken" {
		t.Errorf("message: %v", err)
	}
	t.Setenv(EnvOverride, "off")
	if Detect("") != nil {
		t.Error("off must disable the tool")
	}
}
