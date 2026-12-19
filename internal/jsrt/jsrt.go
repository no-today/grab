// jsrt 模块的 JS 执行边界。
// YouTube 签名求解经此执行 JS；Go 侧不内嵌 JS 引擎。
// 运行时取本机 PATH 上的 bun、deno 或 node。
package jsrt

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// EnvOverride 指定运行时可执行文件路径或名称，覆盖自动探测。
const EnvOverride = "GRAB_JS_RUNTIME"

// Runtime 执行一段脚本：脚本经 stdin 输入，结果取自 stdout。
type Runtime interface {
	Name() string
	Run(ctx context.Context, script string) (string, error)
}

type process struct {
	name string
	path string
	args []string
}

func (p *process) Name() string { return p.name }

func (p *process) Run(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, p.path, p.args...)
	cmd.Stdin = strings.NewReader(script)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", p.name, err, lastLine(errb.String()))
	}
	return out.String(), nil
}

// 按优先级排列：bun 启动最快，deno 默认沙箱，node 最普及。
var candidates = []struct {
	name string
	args []string
}{
	{"bun", []string{"--bun", "run", "-"}},
	{"deno", []string{"run", "--no-prompt", "-"}},
	{"node", []string{"-"}},
}

// Detect 返回第一个可用运行时；均不可用时返回 nil。
func Detect() Runtime {
	if v := os.Getenv(EnvOverride); v != "" {
		for _, c := range candidates {
			if strings.Contains(v, c.name) {
				if path, err := exec.LookPath(v); err == nil {
					return &process{name: c.name, path: path, args: c.args}
				}
			}
		}
	}
	for _, c := range candidates {
		if path, err := exec.LookPath(c.name); err == nil {
			return &process{name: c.name, path: path, args: c.args}
		}
	}
	return nil
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}
