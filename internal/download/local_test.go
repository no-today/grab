package download

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

func TestReadProbe(t *testing.T) {
	const movie = `Input #0, matroska,webm, from 'a.mkv':
  Metadata:
    title           : The Movie
  Duration: 01:02:03.50, start: 0.000000, bitrate: 1101 kb/s
  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 1920x1080 [SAR 1:1 DAR 16:9], 30 fps (default)
  Stream #0:1[0x2](und): Audio: aac (LC) (mp4a / 0x6134706D), 44100 Hz, stereo, fltp, 64 kb/s (default)
  Stream #0:2(chi): Subtitle: subrip (srt) (default) (forced)
    Metadata:
      title           : 简体
  Stream #0:3(eng): Subtitle: hdmv_pgs_subtitle (pgssub)
  Stream #0:4[0x4](chi): Subtitle: ass (ssa)
    Metadata:
      title           : 简英双语
  Stream #0:5: Subtitle: mov_text (tx3g / 0x67337874), 0 kb/s (hearing impaired)
  Stream #0:6: Attachment: ttf
    Metadata:
      title           : font`
	m := &media.Media{}
	readProbe(movie, m)
	if f := m.Formats[0]; f.Kind != media.AV || f.Width != 1920 || f.Height != 1080 || m.Duration.D() != time.Hour+2*time.Minute+3500*time.Millisecond {
		t.Errorf("format %+v, duration %v", f, m.Duration.D())
	}
	// 图片字幕单列但仍占流序号；forced 轨排在最后。
	want := []media.Subtitle{
		{Lang: "zh", Name: "简英双语", URL: "embedded:2", Ext: "ass"},
		{Name: "[SDH]", URL: "embedded:3", Ext: "srt"},
		{Lang: "zh", Name: "简体 [forced]", Forced: true, URL: "embedded:0", Ext: "srt"},
	}
	if !slices.Equal(m.Subtitles, want) {
		t.Errorf("subtitles %+v", m.Subtitles)
	}
	if len(m.ImageSubtitles) != 1 || m.ImageSubtitles[0].Lang != "en" {
		t.Errorf("image subtitles %+v", m.ImageSubtitles)
	}
	const song = `Input #0, mp3, from 'a.mp3':
  Stream #0:0: Audio: mp3 (mp3float), 44100 Hz, stereo, fltp, 320 kb/s
  Stream #0:1: Video: mjpeg (Baseline), yuvj420p(pc), 600x600, 90k tbr (attached pic)`
	m = &media.Media{}
	if readProbe(song, m); m.Formats[0].Kind != media.Audio {
		t.Errorf("cover art counted as video: %+v", m.Formats)
	}
	m = &media.Media{}
	if readProbe("Invalid data found when processing input", m); len(m.Formats) != 0 {
		t.Errorf("not media: %+v", m.Formats)
	}
}

func TestSidecars(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"talk.mp4", "talk.srt", "talk.zh-Hans.vtt", "talk.en.auto.srt", "talk 2.srt", "talk.part two.srt", "talk.txt", "other.srt", "talk.tc.ass", "talk.chs&jpn.ass", "talk.简体.srt", "talk.说明.srt"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	got := map[string]media.Subtitle{}
	for _, s := range sidecars(filepath.Join(dir, "talk.mp4")) {
		got[filepath.Base(s.URL)] = s
	}
	if len(got) != 6 || got["talk.tc.ass"].Lang != "zh-Hant" || got["talk.chs&jpn.ass"].Lang != "zh-Hans" || got["talk.简体.srt"].Lang != "zh-Hans" || got["talk.srt"].Lang != "" || got["talk.zh-Hans.vtt"].Lang != "zh-Hans" || got["talk.en.auto.srt"].Lang != "en" || !got["talk.en.auto.srt"].Auto {
		t.Errorf("%+v", got)
	}
}

// 同一条轨经索引与经 ffmpeg 全片读取，解析出的内容应一致；avi 式的无索引文件走后者。
func TestEmbeddedText(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	srt := filepath.Join(dir, "in.srt")
	os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,500\n第一句, 带逗号\n\n2\n00:00:03,000 --> 00:00:04,000\nsecond\n"), 0o644)
	for _, c := range []struct{ name, codec, ext string }{
		{"a.mkv", "srt", "srt"}, {"b.mkv", "ass", "ass"}, {"c.mp4", "mov_text", "srt"},
	} {
		path := filepath.Join(dir, c.name)
		if out, err := exec.Command(ffmpeg, "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-i", srt, "-map", "0:a", "-map", "1:s", "-c:s", c.codec, "-t", "5", path).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		d := &Downloader{}
		m, err := d.Local(t.Context(), path)
		if err != nil || len(m.Subtitles) == 0 {
			t.Fatalf("%s: %+v, %v", c.name, m, err)
		}
		s := m.Subtitles[len(m.Subtitles)-1]
		body, err := d.FetchSubtitle(t.Context(), m, s)
		segs, _ := subtitle.Parse(body, s.Ext)
		if err != nil || s.Ext != c.ext || len(segs) != 2 || segs[0].Text != "第一句, 带逗号" || segs[0].End.D() != 2500*time.Millisecond || segs[1].Text != "second" {
			t.Errorf("%s: %+v, %v", c.name, segs, err)
		}
	}
}

func TestFileIDFollowsContent(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.WriteFile(a, []byte("one"), 0o644)
	first, err := FileID(a)
	if err != nil {
		t.Fatal(err)
	}
	os.Rename(a, b)
	if moved, _ := FileID(b); moved != first {
		t.Error("the ID changed when the file was renamed")
	}
	os.WriteFile(b, []byte("two"), 0o644)
	if edited, _ := FileID(b); edited == first {
		t.Error("the ID did not change with the content")
	}
}
