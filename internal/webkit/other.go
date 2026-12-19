//go:build !darwin

package webkit

import (
	"context"

	"github.com/no-today/grab/internal/media"
)

// Main 直接执行 run：本平台没有浏览器层，Page 恒为 nil。
func Main(run func() int) int { return run() }

// Run 在本平台不可达：Page 恒为 nil。
func (*Runner) Run(context.Context, string, string) (string, error) {
	return "", media.Errorf(media.ErrNeedsRuntime, site, "the browser layer needs macOS")
}
