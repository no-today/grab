package webkit

import (
	"context"
	"os"
	"testing"

	"github.com/no-today/grab/internal/media"
)

// TestMain 与 cmd/grab 相同：主线程交给 Main，测试在 goroutine 中运行。
func TestMain(m *testing.M) { os.Exit(Main(m.Run)) }

func TestRun(t *testing.T) {
	p := Page()
	if p == nil {
		t.Fatal("Page() is nil while Main serves")
	}
	ctx := context.Background()
	out, err := p.Run(ctx, "about:blank", `await new Promise(r => setTimeout(r, 10)); return "x" + (1 + 1);`)
	if err != nil || out != "x2" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if out, err := p.Run(ctx, "about:blank", `return undefined;`); err != nil || out != "" {
		t.Errorf("undefined: out=%q err=%v", out, err)
	}
	if _, err := p.Run(ctx, "about:blank", `throw new Error("boom");`); media.CodeOf(err) != media.ErrChanged {
		t.Errorf("throw: err=%v", err)
	}
	if _, err := p.Run(ctx, "about:blank", `return 1;`); media.CodeOf(err) != media.ErrChanged {
		t.Errorf("number: err=%v", err)
	}
}

func TestRunCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Page().Run(ctx, "about:blank", `return "x";`); err == nil {
		t.Error("canceled run succeeded")
	}
}
