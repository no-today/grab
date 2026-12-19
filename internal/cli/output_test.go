package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/no-today/grab/internal/download"
)

// 终端下每次刷新都留在同一行：不换行、绘制时关闭自动折行，进度排在标题前面。
func TestProgressTerminal(t *testing.T) {
	var out bytes.Buffer
	p := &progress{w: &out, enabled: true}
	p.start(strings.Repeat("长标题", 30))
	p.update(download.Event{Stage: "video", Done: 0, Total: 100 << 20})
	p.update(download.Event{Stage: "video", Done: 100 << 20, Total: 100 << 20})
	got := out.String()
	if strings.Contains(got, "\n") {
		t.Errorf("progress must stay on one line: %q", got)
	}
	if strings.Count(got, "\033[?7l") != 2 || !strings.HasSuffix(got, "\033[?7h") {
		t.Errorf("every redraw must turn wrapping off and back on: %q", got)
	}
	if strings.Index(got, "100.0%") > strings.LastIndex(got, "长标题") {
		t.Errorf("the title must come last, it is what gets cut: %q", got)
	}
	p.finish()
	if !strings.HasSuffix(out.String(), "\r\033[K") {
		t.Error("finish must clear the line")
	}
	n := out.Len()
	p.finish()
	if out.Len() != n {
		t.Error("finish must not touch the terminal when nothing is drawn")
	}
}

// 管道下只有纯文本行，没有控制字符。
func TestProgressPipe(t *testing.T) {
	var out bytes.Buffer
	p := newProgress(&out)
	p.start("title")
	for done := range int64(101) {
		p.update(download.Event{Stage: "video", Done: done << 20, Total: 100 << 20})
	}
	p.finish()
	want := "title · video   0.0% of 100.0MiB\ntitle · video 100.0% of 100.0MiB\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

// 批量时每行带序号；解析阶段只在终端显示。
func TestProgressItems(t *testing.T) {
	var pipe, term bytes.Buffer
	for _, p := range []*progress{{w: &pipe}, {w: &term, enabled: true}} {
		p.resolving("example.com/b", 2, 3)
		p.start("title")
		p.update(download.Event{Stage: "merge"})
		p.finish()
	}
	if want := "[2/3] title · merge\n"; pipe.String() != want {
		t.Errorf("pipe: got %q, want %q", pipe.String(), want)
	}
	for _, want := range []string{"example.com/b", "[2/3] merge · title"} {
		if !strings.Contains(term.String(), want) {
			t.Errorf("terminal: %q lacks %q", term.String(), want)
		}
	}
}

func TestTimeLeft(t *testing.T) {
	if got := timeLeft(10*time.Second, 1<<30, 3<<30); got != " · about 30s left" {
		t.Errorf("got %q", got)
	}
	if got := timeLeft(time.Second, 1, 1); got != "" {
		t.Errorf("too early to tell, got %q", got)
	}
}
