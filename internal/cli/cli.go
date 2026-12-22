// cli 模块的命令树根。
// 根命令直接下载，text、frame、info 各负责一种结果，全局旗标经配置文件补默认值，错误分类映射为退出码。
package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/no-today/grab/internal/browsercookie"
	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/jsrt"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/webkit"
	"github.com/no-today/grab/internal/ytdlp"
)

// 退出码按错误分类区分，便于脚本判断是否值得重试。2 为用法错误。
var exitCodes = map[media.Code]int{
	media.ErrUnsupported:   3,
	media.ErrNotFound:      4,
	media.ErrLoginRequired: 5,
	media.ErrRateLimited:   6,
	media.ErrGeoBlocked:    7,
	media.ErrChanged:       8,
	media.ErrNeedsRuntime:  9,
	media.ErrNetwork:       10,
}

// 未分类失败的退出码与 JSON code：多为站点以 403 等含义不明的状态拒绝，或 FFmpeg、whisper、文件系统出错。
const (
	exitFailed = 1
	codeFailed = "failed"
)

type usageError struct{}

func (usageError) Error() string { return helpText("用法错误", "usage error") }

var errUsage usageError

// globals 是所有子命令共用的旗标。
type globals struct {
	reg         *extractor.Registry
	stderr      io.Writer
	cookies     string
	fromBrowser string
	proxy       string
	json        bool
	verbose     bool
}

// progress 建立进度输出。-v 的请求日志也写 stderr，此时不做单行刷新，免得两者互相覆盖。
func (g *globals) progress(stderr io.Writer) *progress {
	p := newProgress(stderr)
	p.enabled = p.enabled && !g.verbose
	return p
}

func (g *globals) env(ctx context.Context) (extractor.Env, error) {
	opts := httpx.Options{CookieFile: g.cookies, Proxy: g.proxy}
	if g.fromBrowser != "" {
		cks, err := browsercookie.Load(ctx, g.fromBrowser)
		if err != nil {
			return extractor.Env{}, fmt.Errorf("%w: --cookies-from-browser: %v", errUsage, err)
		}
		opts.Cookies = cks
	}
	if g.verbose {
		opts.Log = slog.New(slog.NewTextHandler(cmp.Or[io.Writer](g.stderr, os.Stderr), &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	c, err := httpx.New(opts)
	if err != nil {
		return extractor.Env{}, err
	}
	env := extractor.Env{HTTP: c}
	if rt := jsrt.Detect(); rt != nil {
		env.JS = rt
	}
	if p := webkit.Page(); p != nil {
		env.Page = p
	}
	if t := ytdlp.Detect(g.proxy); t != nil {
		env.Backup = t
	}
	return env, nil
}

// Run 执行命令并返回进程退出码。
func Run(reg *extractor.Registry, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stdout, quickStart()+"\n\n"+helpText("更多用法见 grab --help。", "See grab --help for more options."))
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := newRoot(reg, stdout, stderr)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return 0
	}
	if _, ok := errors.AsType[silent](err); !ok {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, interrupted(err))
		} else {
			fmt.Fprintln(stderr, err)
		}
	}
	if errors.Is(err, errUsage) {
		return 2
	}
	if code, ok := exitCodes[media.CodeOf(err)]; ok {
		return code
	}
	return exitFailed
}

// interrupted 是用户中断时的提示，代替 context canceled 之类的内部错误；能续传时说明怎么继续。
func interrupted(err error) string {
	if errors.Is(err, download.ErrPaused) {
		return helpText("已中断，下载了的部分已保留。再次运行同一命令即可继续", "Interrupted. The downloaded part is kept; run the same command again to continue")
	}
	return helpText("已中断", "Interrupted")
}

func newRoot(reg *extractor.Registry, stdout, stderr io.Writer) *cobra.Command {
	g := &globals{reg: reg, stderr: stderr}
	root := newDownload(g, stdout, stderr)
	root.SilenceUsage, root.SilenceErrors = true, true
	root.CompletionOptions.HiddenDefaultCmd = true
	root.SuggestionsMinimumDistance = 2
	root.SetHelpFunc(printHelp)
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		flags := cmd.Flags()
		if cmd.HasParent() {
			flags = cmd.InheritedFlags() // 下载目录等默认值只对根命令生效。
		}
		if err := applyConfig(flags); err != nil {
			return fmt.Errorf("%w: config: %v", errUsage, err)
		}
		return nil
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		// -x 是 yt-dlp 的写法，用户与 agent 常先猜它。
		if flag, ok := errors.AsType[*pflag.NotExistError](err); ok && flag.GetSpecifiedName() == "x" && flag.GetSpecifiedShortnames() != "" {
			return fmt.Errorf(helpText(`%w: 只下载音频请用 grab "链接" --audio`, `%w: for audio only, use grab "URL" --audio`), errUsage)
		}
		return fmt.Errorf(helpText("%w: %v（用 %s --help 查看用法）", "%w: %v (see %s --help)"), errUsage, err, cmd.CommandPath())
	})
	pf := root.PersistentFlags()
	pf.BoolP("help", "h", false, helpText("查看用法", "Show help"))
	root.Version = version()
	root.Flags().Bool("version", false, helpText("显示版本", "Show the version"))
	root.SetVersionTemplate("grab {{.Version}}\n")
	pf.StringVar(&g.fromBrowser, "cookies-from-browser", "", helpText("使用 `chrome` 等浏览器的登录状态（macOS）", "Use a browser sign-in, e.g. `chrome` (macOS)"))
	pf.StringVar(&g.cookies, "cookies", "", helpText("从 `cookies.txt` 读取登录状态", "Read login cookies from `cookies.txt`"))
	pf.StringVar(&g.proxy, "proxy", "", helpText("使用代理地址 `URL`", "Use a proxy `URL`"))
	pf.BoolVar(&g.json, "json", false, helpText("输出 JSON，方便脚本读取", "Print JSON for scripts"))
	pf.BoolVarP(&g.verbose, "verbose", "v", false, helpText("显示网络请求，方便排查错误", "Log HTTP requests for troubleshooting"))
	root.RegisterFlagCompletionFunc("cookies-from-browser", completeBrowser)
	root.RegisterFlagCompletionFunc("proxy", completeProxy)

	root.AddCommand(
		newText(g, stdout, stderr),
		newFrame(g, stdout, stderr),
		newInfo(g, stdout, stderr),
	)
	return root
}

// 根命令直接接收链接，拦住拼错的命令，避免把后面的链接当成下载任务。
func downloadArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf(helpText("%w: 请提供视频链接，例如 grab \"链接\"", "%w: provide a video link, e.g. grab \"URL\""), errUsage)
	}
	first := strings.TrimSpace(args[0])
	if first != "-" && !strings.ContainsAny(first, "./") {
		// 三个字母以内改两处几乎能变成任何命令（get → text），不猜。
		if names := cmd.SuggestionsFor(first); len(first) > 3 && len(names) > 0 {
			return fmt.Errorf(helpText("%w: 没有 %q 命令，你想用的是 grab %s 吗？", "%w: unknown command %q. Did you mean grab %s?"), errUsage, first, names[0])
		}
		return fmt.Errorf(helpText("%w: 请直接输入 grab \"链接\"，可用命令有 text、frame、info", "%w: use grab \"URL\" or choose text, frame or info"), errUsage)
	}
	return nil
}

func incompatible(a, b string) error {
	return fmt.Errorf(helpText("%w: %s 和 %s 只能选一个", "%w: choose either %s or %s"), errUsage, a, b)
}

// usageArgs 把参数个数错误归为用法错误（退出码 2）。
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return fmt.Errorf(helpText("%w: 请使用 grab %s", "%w: use grab %s"), errUsage, cmd.Use)
		}
		return nil
	}
}

func oneURL(args []string) string { return strings.TrimSpace(args[0]) }
