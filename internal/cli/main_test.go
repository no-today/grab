package cli

import (
	"os"
	"testing"
)

// 测试不读开发者本机的 ~/.config/grab/config；要测配置的用例自行 withConfig。
func TestMain(m *testing.M) {
	os.Setenv(EnvConfig, os.DevNull)
	os.Exit(m.Run())
}
