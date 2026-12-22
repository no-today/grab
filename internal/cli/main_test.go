package cli

import (
	"os"
	"testing"

	"github.com/no-today/grab/internal/ytdlp"
)

// 测试不读开发者本机的 ~/.config/grab/config；要测配置的用例自行 withConfig。
func TestMain(m *testing.M) {
	os.Setenv(EnvConfig, os.DevNull)
	os.Setenv(ytdlp.EnvOverride, "off") // 结果不取决于开发者是否装了 yt-dlp
	os.Exit(m.Run())
}
