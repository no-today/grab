package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

func TestChoose(t *testing.T) {
	yt := []media.Subtitle{
		{Lang: "de-DE", URL: "de"},
		{Lang: "en", Auto: true, URL: "en-auto"},
		{Lang: "en", URL: "en"},
		{Lang: "ja", URL: "ja"},
	}
	for _, c := range []struct {
		name  string
		subs  []media.Subtitle
		langs []string
		want  string
	}{
		{"spoken language, human track first", yt, nil, "en"},
		{"preferred language", yt, []string{"ja"}, "ja"},
		{"preferred missing falls back to spoken", yt, []string{"fr"}, "en"},
		{"only auto", []media.Subtitle{{Lang: "zh", Auto: true, URL: "ai-zh"}}, nil, "ai-zh"},
		{"no auto: first human", []media.Subtitle{{Lang: "ko", URL: "ko"}}, nil, "ko"},
		{"none", nil, nil, ""},
	} {
		got := ""
		if s := choose(c.subs, c.langs); s != nil {
			got = s.URL
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

// 标为 forced 的轨只有零星几句时跳过；标记有误、实为全片对白时照用；指定序号时不跳过。
func TestForcedTrack(t *testing.T) {
	dir := t.TempDir()
	file := func(name string, lines int) media.Subtitle {
		var segs []subtitle.Segment
		for i := range lines {
			at := media.Seconds(time.Duration(i) * time.Second)
			segs = append(segs, subtitle.Segment{Start: at, End: at, Text: fmt.Sprintf("%s %d", name, i)})
		}
		path := filepath.Join(dir, name+".srt")
		if err := os.WriteFile(path, []byte(subtitle.SRT(segs)), 0o644); err != nil {
			t.Fatal(err)
		}
		return media.Subtitle{Lang: name, URL: path, Ext: "srt", Forced: name == "en"}
	}
	for _, c := range []struct {
		lines, track int
		want         string
	}{{2, 0, "zh"}, {60, 0, "en"}, {2, 1, "en"}} {
		m := &media.Media{Site: "file", ID: "x", File: filepath.Join(dir, "a.mkv"), Duration: media.Seconds(10 * time.Minute),
			Subtitles: []media.Subtitle{file("en", c.lines), file("zh", 60)}}
		got, err := Get(t.Context(), m, Options{Downloader: &download.Downloader{}, Langs: []string{"en"}, Track: c.track, CacheDir: dir})
		if err != nil || got.Lang != c.want || (c.want == "zh") != (len(got.Warnings) == 1) {
			t.Errorf("%+v: %+v, %v", c, got, err)
		}
	}
}
