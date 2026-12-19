// cli 模块的配置文件层。
// 读取 ~/.config/grab/config 的「键 = 值」行，在命令行解析后填入未给出的旗标，命令行优先。
package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/pflag"
)

// EnvConfig 指定配置文件路径，覆盖默认位置。
const EnvConfig = "GRAB_CONFIG"

// configKeys 是配置文件允许的键，与同名长旗标一一对应。
var configKeys = []string{
	"output", "subs", "embed-subs", "quality", "format", "audio",
	"cookies", "cookies-from-browser", "proxy",
}

type setting struct {
	key, value string
	line       int
}

// loadConfig 每个进程只读一次。
var loadConfig = sync.OnceValues(readConfig)

// readConfig 读取并校验配置文件；文件不存在不算错误。
func readConfig() ([]setting, error) {
	path := configPath()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []setting
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"`)
		if !ok || !slices.Contains(configKeys, k) {
			return nil, fmt.Errorf("%s:%d: unknown setting %q (known: %s)", path, n, k, strings.Join(configKeys, ", "))
		}
		s := setting{k, expandHome(v), n}
		if i := slices.IndexFunc(out, func(x setting) bool { return x.key == k }); i >= 0 {
			out[i] = s
		} else {
			out = append(out, s)
		}
	}
	return out, sc.Err()
}

// applyConfig 在命令行解析之后，把配置写入 fs 中命令行未给出的同名旗标；子命令只继承通用设置。
func applyConfig(fs *pflag.FlagSet) error {
	settings, err := loadConfig()
	if err != nil {
		return err
	}
	for _, s := range settings {
		f := fs.Lookup(s.key)
		if f == nil || f.Changed {
			continue
		}
		// 配置只提供默认值，Changed 留给命令行显式传入的参数。
		if err := f.Value.Set(s.value); err != nil {
			return fmt.Errorf("%s:%d: %s: %v", configPath(), s.line, s.key, err)
		}
	}
	return nil
}

// configValue 返回配置文件中 key 的值；没有或读取失败时为空串。frame 据 output 找已下载文件。
func configValue(key string) string {
	settings, _ := loadConfig()
	for _, s := range settings {
		if s.key == key {
			return s.value
		}
	}
	return ""
}

// configPath 依次取 $GRAB_CONFIG、$XDG_CONFIG_HOME/grab/config、~/.config/grab/config。
// macOS 上也用 ~/.config，与多数命令行工具一致。
func configPath() string {
	if p := os.Getenv(EnvConfig); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "grab", "config")
}

func expandHome(v string) string {
	if !strings.HasPrefix(v, "~/") {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return v
	}
	return filepath.Join(home, v[2:])
}
