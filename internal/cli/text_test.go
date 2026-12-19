package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
	"github.com/no-today/grab/internal/transcript"
)

func TestTimeRange(t *testing.T) {
	from, to, err := timeRange("1:30", "1:02:03")
	if err != nil || from != 90*time.Second || to != time.Hour+2*time.Minute+3*time.Second {
		t.Errorf("got %v %v %v", from, to, err)
	}
	for _, c := range [][2]string{{"x", ""}, {"", "1:2:3:4"}, {"10:00", "5:00"}, {"-5", ""}} {
		if _, _, err := timeRange(c[0], c[1]); !errors.Is(err, errUsage) {
			t.Errorf("%q: want usage error, got %v", c, err)
		}
	}
}

func TestClip(t *testing.T) {
	sec := func(n int) media.Seconds { return media.Seconds(time.Duration(n) * time.Second) }
	segs := []subtitle.Segment{{Start: sec(0), End: sec(10)}, {Start: sec(10), End: sec(20)}, {Start: sec(20), End: sec(30)}}
	if got := clip(segs, 15*time.Second, 20*time.Second); len(got) != 1 || got[0].Start != sec(10) {
		t.Errorf("got %+v", got)
	}
	if got := clip(segs, 0, 0); len(got) != 3 {
		t.Errorf("no range: got %d", len(got))
	}
}

func TestFrameTimes(t *testing.T) {
	min := time.Minute
	cases := []struct {
		name string
		o    frameOptions
		dur  time.Duration
		want []time.Duration
	}{
		{"at, pasted from text", frameOptions{at: "[00:39:48],41:10"}, time.Hour, []time.Duration{39*min + 48*time.Second, 41*min + 10*time.Second}},
		{"around clamps at 0", frameOptions{around: "0:01"}, 0, []time.Duration{0, time.Second, 2 * time.Second, 3 * time.Second, 4 * time.Second}},
		{"range every", frameOptions{from: "1:00", to: "1:20", every: "10s"}, 0, []time.Duration{min, min + 10*time.Second, min + 20*time.Second}},
		{"range grid spreads", frameOptions{from: "0", to: "30", grid: "2x2"}, 0, []time.Duration{0, 10 * time.Second, 20 * time.Second, 30 * time.Second}},
		{"around stops at the end", frameOptions{around: "17"}, 19 * time.Second, []time.Duration{14 * time.Second, 15 * time.Second, 16 * time.Second, 17 * time.Second, 18 * time.Second}},
		{"range stops at the end", frameOptions{from: "10", to: "30", every: "4s"}, 19 * time.Second, []time.Duration{10 * time.Second, 14 * time.Second, 18 * time.Second}},
		{"grid alone covers the video", frameOptions{grid: "2x2"}, 31 * time.Second, []time.Duration{0, 10 * time.Second, 20 * time.Second, 30 * time.Second}},
	}
	for _, c := range cases {
		p, err := c.o.plan()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := p.times(c.dur)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v err %v", c.name, got, err)
		}
	}
	for name, o := range map[string]frameOptions{
		"two modes":    {at: "1", around: "2"},
		"past the end": {at: "2:00"},
		"around past":  {around: "1:01"}, // 中心在片外，前 3 秒仍在片内
		"from past":    {from: "1:30", to: "2:00"},
		"over max":     {from: "0", to: "10:00", every: "1s"},
	} {
		p, err := o.plan()
		if err == nil {
			_, err = p.times(time.Minute)
		}
		if !errors.Is(err, errUsage) {
			t.Errorf("%s: want usage error, got %v", name, err)
		}
	}
}

func TestFrameDefaults(t *testing.T) {
	for _, c := range []struct {
		o                 frameOptions
		cols, rows, count int
	}{
		{frameOptions{}, 4, 3, 12},
		{frameOptions{from: "5", to: "16"}, 4, 3, 12},
		{frameOptions{grid: "2x2"}, 2, 2, 4},
		{frameOptions{every: "10s"}, 0, 0, 3},
		{frameOptions{at: "5"}, 0, 0, 1},
		{frameOptions{around: "5"}, 0, 0, 7},
		{frameOptions{scenes: true}, 0, 0, 0},
	} {
		o := c.o
		p, err := o.plan()
		cols, rows := p.cols, p.rows
		if err != nil || cols != c.cols || rows != c.rows {
			t.Errorf("%+v: layout %dx%d, err %v", o, cols, rows, err)
		}
		if !o.scenes {
			times, err := p.times(30 * time.Second)
			if err != nil || len(times) != c.count {
				t.Errorf("%+v: times %v, err %v", o, times, err)
			}
		}
	}
}

func TestOverviewGridCapacity(t *testing.T) {
	for grid, want := range map[string]int{"6x6": 36, "10x10": 100} {
		p, err := (frameOptions{grid: grid}).plan()
		if err != nil {
			t.Fatal(err)
		}
		times, err := p.times(2 * time.Minute)
		if err != nil || len(times) != want {
			t.Errorf("%s: got %d times, err %v", grid, len(times), err)
		}
	}
}

func TestFrameErrorLanguage(t *testing.T) {
	for _, c := range []struct{ locale, clock, end string }{
		{"C", "invalid time", "past the end of the video"},
		{"zh_CN.UTF-8", "无法识别", "超过了视频时长"},
	} {
		t.Setenv("LC_ALL", c.locale)
		if _, err := (frameOptions{at: "abc"}).plan(); err == nil || !strings.Contains(err.Error(), c.clock) {
			t.Errorf("%s: %v", c.locale, err)
		}
		p, err := (frameOptions{at: "99"}).plan()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.times(time.Minute); err == nil || !strings.Contains(err.Error(), c.end) {
			t.Errorf("%s: %v", c.locale, err)
		}
	}
}

func TestParseGrid(t *testing.T) {
	if c, r, err := parseGrid("4x3"); c != 4 || r != 3 || err != nil {
		t.Errorf("got %d %d %v", c, r, err)
	}
	for _, s := range []string{"4", "0x3", "11x1", "axb"} {
		if _, _, err := parseGrid(s); !errors.Is(err, errUsage) {
			t.Errorf("%q: want usage error", s)
		}
	}
}

func TestWithMarks(t *testing.T) {
	sec := func(n int) media.Seconds { return media.Seconds(time.Duration(n) * time.Second) }
	segs := []subtitle.Segment{{Start: sec(30), End: sec(35), Text: "a"}, {Start: sec(80), End: sec(85), Text: "b"}}
	quiet := []subtitle.Span{{Start: 0, End: sec(30)}, {Start: sec(35), End: sec(80)}, {Start: sec(85), End: sec(120)}}
	var marks []subtitle.Segment
	for _, q := range quiet {
		marks = append(marks, quietLine(q, false))
	}
	got := withMarks(segs, marks)
	if len(got) != 5 || got[1].Text != "a" || got[3].Text != "b" || got[2].Start != sec(35) {
		t.Fatalf("got %+v", got)
	}
}

func TestPlainTranscript(t *testing.T) {
	data := &transcript.Transcript{
		Title:    "标题",
		Segments: []subtitle.Segment{{Text: "第一句。"}},
		Quiet:    []subtitle.Span{{End: media.Seconds(time.Minute)}},
	}
	var out bytes.Buffer
	printTranscript(&out, data, textOptions{})
	if !strings.Contains(out.String(), "# 标题") || !strings.Contains(out.String(), "[00:00:00] 第一句。") {
		t.Errorf("default: %q", out.String())
	}
	out.Reset()
	printTranscript(&out, data, textOptions{plain: true})
	if out.String() != "第一句。\n" {
		t.Errorf("plain: %q", out.String())
	}
}

// 本地文件：旁边的字幕优先，时长与有无画面读自文件；写错的路径不当作网址。
func TestTextLocalFile(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	t.Setenv("GRAB_CACHE", filepath.Join(dir, "cache"))
	t.Setenv("LC_ALL", "C")
	withConfig(t, "")
	talk := filepath.Join(dir, "talk.wav")
	if out, err := exec.Command(ffmpeg, "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "40", talk).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("talk.en.srt", "1\n00:00:00,000 --> 00:00:02,000\nHello there.\n")
	write("notes.mp4", "not a video")
	run := func(args ...string) (int, string) {
		var out, log bytes.Buffer
		code := Run(nil, append([]string{"text"}, args...), &out, &log)
		return code, out.String() + log.String()
	}
	if code, got := run(talk); code != 0 || !strings.Contains(got, "Hello there.") || !strings.Contains(got, "text from: subtitle (en)") ||
		!strings.Contains(got, "(no speech for 38s)") || strings.Contains(got, "picture") {
		t.Errorf("exit %d: %s", code, got)
	}
	if code, got := run(talk, "--json"); code != 0 || !strings.Contains(got, `"audio_only":true`) || !strings.Contains(got, `"duration":40`) {
		t.Errorf("exit %d: %s", code, got)
	}
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{talk, "--screen"}, 3, "no picture"},
		{[]string{talk, "--track", "1", "--plain"}, 0, "Hello there."},
		{[]string{talk, "--track", "2"}, 4, "no subtitle track 2"},
		{[]string{talk, "--track", "1", "--speech"}, 2, "--track or --speech"},
		{[]string{filepath.Join(dir, "notes.mp4")}, 3, "not a video or audio file"},
		{[]string{"missing.mp4"}, 4, "no such file"},
		{[]string{dir}, 3, "is a folder"},
	} {
		if code, got := run(c.args...); code != c.code || !strings.Contains(got, c.want) {
			t.Errorf("%v: exit %d: %s", c.args, code, got)
		}
	}
}
