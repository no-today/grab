package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/pflag"
)

// 每个允许的配置键都必须是根命令可见的旗标（自身或全局），否则配置写了也不生效。
func TestConfigKeysAreFlags(t *testing.T) {
	root := newRoot(nil, io.Discard, io.Discard)
	for _, k := range configKeys {
		if root.Flag(k) == nil {
			t.Errorf("config key %q has no download flag", k)
		}
	}
}

func withConfig(t *testing.T, body string) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte(body), 0o644)
	useConfig(t, p)
}

// useConfig 让本用例读取 path，结束后还原，配置不会漏进后面的用例。
func useConfig(t *testing.T, path string) {
	t.Setenv(EnvConfig, path)
	old := loadConfig
	loadConfig = sync.OnceValues(readConfig)
	t.Cleanup(func() { loadConfig = old })
}

func downloadFlagSet() (*pflag.FlagSet, *downloadOptions) {
	var o downloadOptions
	fs := pflag.NewFlagSet("grab", pflag.ContinueOnError)
	downloadFlags(fs, &o)
	return fs, &o
}

func TestFrameUsesOnlySharedConfig(t *testing.T) {
	withConfig(t, "output = ~/Downloads\nproxy = http://localhost:8080\n")
	root := newRoot(nil, io.Discard, io.Discard)
	cmd, _, err := root.Find([]string{"frame"})
	if err != nil {
		t.Fatal(err)
	}
	if err := root.PersistentPreRunE(cmd, nil); err != nil {
		t.Fatal(err)
	}
	if cmd.Flag("output").Value.String() != "" || cmd.Flag("proxy").Value.String() != "http://localhost:8080" || cmd.Flag("proxy").Changed {
		t.Fatal("frame should inherit proxy but keep its cache directory")
	}
}

func TestConfigFillsUnsetFlags(t *testing.T) {
	withConfig(t, "# defaults\noutput = ~/Downloads\noutput = ~/Movies\nsubs = \"zh,en\"\nquality = low\n")
	fs, o := downloadFlagSet()
	if err := fs.Parse([]string{"--quality", "1080"}); err != nil {
		t.Fatal(err)
	}
	if err := applyConfig(fs); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if o.dir != filepath.Join(home, "Movies") || o.subs != "zh,en" || o.spec.Quality != 1080 {
		t.Errorf("dir %q subs %q quality %s", o.dir, o.subs, o.spec.Quality)
	}
}

func TestConfigUnknownKey(t *testing.T) {
	withConfig(t, "ouput = ~/Movies\n")
	fs, _ := downloadFlagSet()
	if err := applyConfig(fs); err == nil || !strings.Contains(err.Error(), `"ouput"`) {
		t.Errorf("got %v", err)
	}
}

// 仓库的推荐配置（make setup 写入用户目录）必须能被解析。
func TestExampleConfigParses(t *testing.T) {
	abs, _ := filepath.Abs("../../config.example")
	useConfig(t, abs)
	settings, err := loadConfig()
	if err != nil || len(settings) == 0 {
		t.Fatalf("settings %v err %v", settings, err)
	}
	fs, _ := downloadFlagSet()
	if err := applyConfig(fs); err != nil {
		t.Error(err)
	}
}
