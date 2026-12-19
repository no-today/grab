package download

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/no-today/grab/internal/media"
)

// 路径优先级：显式参数 > GRAB_FFMPEG > PATH。
func TestFindFFmpegEnv(t *testing.T) {
	t.Setenv(EnvFFmpeg, "/usr/bin/true")
	if f, err := findFFmpeg(""); err != nil || f.path != "/usr/bin/true" {
		t.Errorf("env ignored: %v %v", f, err)
	}
	if f, err := findFFmpeg("/bin/echo"); err != nil || f.path != "/bin/echo" {
		t.Errorf("override ignored: %v %v", f, err)
	}
	t.Setenv(EnvFFmpeg, "/nonexistent/ffmpeg")
	if _, err := findFFmpeg(""); media.CodeOf(err) != media.ErrNeedsRuntime {
		t.Errorf("want needs_runtime, got %v", err)
	}
}

// 清单下载：时长已知报告百分比，未知报告字节数。
func TestManifestProgress(t *testing.T) {
	ff, err := findFFmpeg("")
	if err != nil {
		t.Skip("needs ffmpeg")
	}
	list := filepath.Join(t.TempDir(), "v.m3u8")
	if out, err := exec.Command(ff.path, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=d=4:s=160x120:r=10", "-f", "hls", list).CombinedOutput(); err != nil {
		t.Skipf("cannot make a test stream: %s", out)
	}
	for _, dur := range []time.Duration{4 * time.Second, 0} {
		var last Event
		d := &Downloader{Progress: func(e Event) { last = e }}
		m := &media.Media{ID: "v", Duration: media.Seconds(dur), Formats: []media.Format{{ID: "hls", Kind: media.Video, Protocol: media.HLS, URL: list}}}
		if _, err := d.one(t.Context(), m, &m.Formats[0], filepath.Join(t.TempDir(), "out"), "video"); err != nil {
			t.Fatal(err)
		}
		if last.Percent != (dur > 0) || last.Percent && last.Done != 100 || last.Done <= 0 {
			t.Errorf("duration %v: last event %+v", dur, last)
		}
	}
}
