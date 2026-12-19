// browsercookie 模块入口。
// 把「浏览器[:配置名]」解析为本机浏览器 Cookie，供 cli 灌入 httpx；只读，不改浏览器数据。
package browsercookie

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// browser 描述一个 Chromium 系浏览器在 macOS 上的数据目录与钥匙串条目。
type browser struct {
	name     string
	dir      string // 相对 ~/Library/Application Support
	keychain string // 「xxx Safe Storage」条目名
}

var browsers = []browser{
	{"chrome", "Google/Chrome", "Chrome Safe Storage"},
	{"edge", "Microsoft Edge", "Microsoft Edge Safe Storage"},
	{"brave", "BraveSoftware/Brave-Browser", "Brave Safe Storage"},
	{"arc", "Arc/User Data", "Arc Safe Storage"},
	{"chromium", "Chromium", "Chromium Safe Storage"},
}

// Browsers 返回可用的浏览器名。
func Browsers() []string {
	out := make([]string, len(browsers))
	for i, b := range browsers {
		out[i] = b.name
	}
	return out
}

// Choice 是一个可传给 Load 的取值及其说明。
type Choice struct {
	Spec  string // 如 chrome、chrome:Profile 4
	Label string // 如「最近使用：Profile 5」「no today · a@b.c」
}

// Choices 列出本机已安装浏览器及其配置，供命令行补全。只读 Local State 与目录，不触碰钥匙串。
func Choices() []Choice {
	home, err := os.UserHomeDir()
	if err != nil || runtime.GOOS != "darwin" {
		return nil
	}
	var out []Choice
	for _, b := range browsers {
		root := filepath.Join(home, "Library", "Application Support", b.dir)
		ps := profiles(root)
		if len(ps) == 0 {
			continue
		}
		out = append(out, Choice{Spec: b.name, Label: "last used: " + lastProfile(root)})
		for _, p := range ps {
			out = append(out, Choice{Spec: b.name + ":" + p.Spec, Label: p.Label})
		}
	}
	return out
}

// Load 读取 spec（如 chrome、chrome:Profile 5）指定浏览器配置的全部 Cookie。
// 省略配置名时取浏览器最近使用的配置。Cookie.Domain 保留浏览器原值：以点开头为域 Cookie，否则为主机 Cookie。
func Load(ctx context.Context, spec string) ([]*http.Cookie, error) {
	if runtime.GOOS != "darwin" {
		return nil, fmt.Errorf("reading browser cookies works on macOS only; export a cookies.txt and pass --cookies")
	}
	name, profile, _ := strings.Cut(spec, ":")
	i := slices.IndexFunc(browsers, func(b browser) bool { return b.name == strings.ToLower(name) })
	if i < 0 {
		return nil, fmt.Errorf("unknown browser %q (known: %s)", name, strings.Join(Browsers(), ", "))
	}
	b := browsers[i]
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, "Library", "Application Support", b.dir)
	if _, err := os.Stat(root); err != nil {
		return nil, fmt.Errorf("%s is not installed (no %s)", b.name, root)
	}
	return readChromium(ctx, b, root, profile)
}
