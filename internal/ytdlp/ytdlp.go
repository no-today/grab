// ytdlp 模块，外部命令 yt-dlp 的边界。
// 自研解析失败或没有对应站点时，注册表经 extractor.Backup 调用它。它只负责解析出地址，取流仍由 grab 完成。
// 匿名运行：不读用户的 yt-dlp 配置，也不把 grab 的登录 Cookie 交给它。
package ytdlp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
)

// EnvOverride 指定 yt-dlp 的路径或名称；指向不存在的程序（如 off）即停用。
const EnvOverride = "GRAB_YTDLP"

const (
	name = "yt-dlp"
	// timeout 约束一次解析。大型列表用 --flat-playlist，不会逐条解析。
	timeout = 90 * time.Second
	// killDelay 是取消后等待子进程关闭输出的上限，防止它派生的 JS 运行时占住管道。
	killDelay = 3 * time.Second
)

// Tool 是本机的 yt-dlp。
type Tool struct {
	path  string
	proxy string
}

// Detect 查找 yt-dlp，找不到时返回 nil。proxy 为空时由 yt-dlp 自行读取环境变量。
func Detect(proxy string) *Tool {
	path, err := exec.LookPath(cmp.Or(os.Getenv(EnvOverride), name))
	if err != nil {
		return nil
	}
	return &Tool{path: path, proxy: proxy}
}

func (t *Tool) Name() string { return name }

// Extract 解析 rawURL；limit 大于 0 时列表只取前 limit 条。
func (t *Tool) Extract(ctx context.Context, rawURL string, limit int) (*media.Media, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.path, t.args(rawURL, limit)...)
	cmd.WaitDelay = killDelay
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, media.Wrap(media.ErrNetwork, name, ctx.Err(), "no answer")
		}
		return nil, failure(errb.String(), err)
	}
	var in info
	if err := json.Unmarshal(out.Bytes(), &in); err != nil {
		return nil, media.Wrap(media.ErrChanged, name, err, "unreadable output")
	}
	return in.media()
}

func (t *Tool) args(rawURL string, limit int) []string {
	args := []string{"--ignore-config", "--no-warnings", "--no-progress", "--socket-timeout", "20",
		"--dump-single-json", "--flat-playlist", "--no-playlist"}
	if limit > 0 {
		args = append(args, "--playlist-end", strconv.Itoa(limit))
	}
	if t.proxy != "" {
		args = append(args, "--proxy", t.proxy)
	}
	return append(args, "--", rawURL)
}

// failure 取 stderr 中的 ERROR 行；yt-dlp 不认识的链接归为 unsupported，其余不分类。
func failure(stderr string, err error) error {
	for line := range strings.Lines(stderr) {
		msg, ok := strings.CutPrefix(strings.TrimSpace(line), "ERROR: ")
		if !ok {
			continue
		}
		if strings.Contains(msg, "Unsupported URL") {
			return media.Errorf(media.ErrUnsupported, name, "%s", msg)
		}
		msg, _, _ = strings.Cut(msg, "; please report this issue")
		return errors.New(msg)
	}
	return fmt.Errorf("%s: %w", name, err)
}
