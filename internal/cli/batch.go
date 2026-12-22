// cli 模块的批处理器。
// 下载与 text 共用：链接可来自参数或 stdin（-），列表展开为条目，逐条处理与报错；--json 时每条输出一行 JSON（JSONL），错误也是结构化记录。
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

// runner 逐条解析链接并交给 each 处理。
type runner struct {
	reg   *extractor.Registry
	env   extractor.Env
	json  bool
	limit int // 列表只取前 N 条，0 为全部
	// local 非空时，指向本地文件的参数交给它打开，不经站点解析。
	local  func(ctx context.Context, path string) (*media.Media, error)
	stdout io.Writer
	stderr io.Writer
	bar    *progress
}

// each 处理一条 Media，返回 --json 时输出的记录；非 --json 时自行向 stdout 写结果。
type each func(ctx context.Context, m *media.Media) (record any, err error)

// failure 是处理失败时的 JSON 记录。
type failure struct {
	URL   string    `json:"url"`
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"` // media.Code，如 not_found、needs_runtime；未分类为 failed
	Message string `json:"message"`
}

func errorInfo(err error) errorBody {
	code := string(media.CodeOf(err))
	if code == "" {
		code = codeFailed
	}
	return errorBody{Code: code, Message: err.Error()}
}

// run 处理全部链接；任一条失败时返回 silent 包装的首个错误（已逐条报告），退出码取其分类。
func (r *runner) run(ctx context.Context, urls []string, fn each) error {
	var firstErr error
	queue := append([]string(nil), urls...)
	env := r.env
	env.Limit = r.limit
	n := 1 // 正在处理第几条；列表展开前算一条，展开后由条目代替
	for len(queue) > 0 {
		raw := queue[0]
		queue = queue[1:]
		r.bar.resolving(raw, n, n+len(queue))
		m, err := r.open(ctx, env, raw)
		if err == nil && m.IsList() {
			entries := m.Entries
			if r.limit > 0 {
				entries = entries[:min(r.limit, len(entries))]
			}
			for _, e := range entries {
				queue = append(queue, e.URL)
			}
			r.bar.finish()
			continue
		}
		n++
		var rec any
		if err == nil {
			rec, err = withRenewal(ctx, r.reg, env, raw, m, r.bar, func(m *media.Media) (any, error) { return fn(ctx, m) })
		}
		r.bar.finish()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			switch {
			case r.json:
				printJSONLine(r.stdout, failure{URL: raw, Error: errorInfo(err)})
			case ctx.Err() != nil:
				fmt.Fprintln(r.stderr, interrupted(err))
			default:
				fmt.Fprintf(r.stderr, "error: %s: %v\n", raw, err)
			}
			if ctx.Err() != nil {
				break // 被中断：不再处理后续链接
			}
			continue
		}
		if r.json {
			printJSONLine(r.stdout, rec)
		}
	}
	if firstErr != nil {
		return silent{firstErr}
	}
	return nil
}

// linkRenewals 是流地址被拒后重新解析的次数上限；站点真的不给时再多也没用，还会招来风控。
const linkRenewals = 2

// withRenewal 对 m 执行 fn。流地址有时效，有的还绑定出口 IP，用到一半也可能被 403 拒绝，
// 换新地址即可恢复：重新解析后再做一遍，已完成的文件跳过，未完成的从断点继续。
func withRenewal[T any](ctx context.Context, reg *extractor.Registry, env extractor.Env, raw string, m *media.Media, bar *progress, fn func(*media.Media) (T, error)) (T, error) {
	for renewed := 0; ; renewed++ {
		bar.start(m.Title)
		out, err := fn(m)
		refused, ok := errors.AsType[*httpx.StatusError](err)
		if !ok || refused.Status != http.StatusForbidden || renewed == linkRenewals || ctx.Err() != nil {
			return out, err
		}
		bar.note("%s", helpText("视频地址被拒（HTTP 403），正在重新获取", "video link refused (HTTP 403), getting a new one"))
		if m, err = renew(ctx, reg, env, raw, renewed+1 == linkRenewals); err != nil {
			return out, err
		}
		bar.via(m)
	}
}

// renew 重新解析链接。最后一次改用后备工具，换一种客户端身份取地址；没有后备或它失败时仍用原解析器。
func renew(ctx context.Context, reg *extractor.Registry, env extractor.Env, raw string, last bool) (*media.Media, error) {
	if last && env.Backup != nil {
		if m, err := reg.Backup(ctx, env, raw); err == nil {
			return m, nil
		}
	}
	return reg.Extract(ctx, env, raw)
}

func (r *runner) open(ctx context.Context, env extractor.Env, raw string) (*media.Media, error) {
	if r.local != nil {
		if ok, err := localFile(raw); err != nil {
			return nil, err
		} else if ok {
			return r.local(ctx, raw)
		}
	}
	m, err := r.reg.Extract(ctx, env, raw)
	r.bar.via(m)
	return m, err
}

// readURLs 展开参数中的 "-"：从 in 逐行读取链接，忽略空行与 # 注释。
func readURLs(args []string, in io.Reader) ([]string, error) {
	var out []string
	for _, a := range args {
		if a != "-" {
			out = append(out, strings.TrimSpace(a))
			continue
		}
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") {
				out = append(out, line)
			}
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no links given", errUsage)
	}
	return out, nil
}

// silent 表示错误已逐条报告，Run 只取其退出码。
type silent struct{ error }

func (s silent) Unwrap() error { return s.error }

// printJSON 输出缩进的单个 JSON 文档（info）。
func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// printJSONLine 输出紧凑的一行 JSON（JSONL 流中的一条）。
func printJSONLine(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}
