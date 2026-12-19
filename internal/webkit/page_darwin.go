// webkit 模块在 macOS 上的页面执行：经 purego 调用 AppKit 与 WebKit，不需要 cgo。
// 只由主线程调用（Main 分派）；每次任务新建一个不落盘的 WKWebView，结束即释放。
package webkit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/no-today/grab/internal/cocoa"
	"github.com/no-today/grab/internal/media"
)

const (
	// activationPolicyProhibited 让进程不出现在 Dock，也不抢焦点。
	activationPolicyProhibited = 2
	// safariName 追加在 WebKit 默认 UA 之后，使页面把它当作桌面 Safari。
	safariName = "Version/18.0 Safari/605.1.15"
	tick       = 50 * time.Millisecond
	// maxAttempts 限定页面被替换后重新执行脚本的次数。
	maxAttempts = 3
	// msgUnreachable 是 WebKit 在脚本所在页面被替换时报告的异常原文；它与脚本异常同属 WKErrorJavaScriptExceptionOccurred，只能按原文区分。
	msgUnreachable = "Completion handler for function call is no longer reachable"
)

var frameworks = []string{
	"/System/Library/Frameworks/AppKit.framework/AppKit",
	"/System/Library/Frameworks/WebKit.framework/WebKit",
}

var (
	setupOnce sync.Once
	setupErr  error
	// defaultMode 即 NSDefaultRunLoopMode；运行循环按名字识别模式。
	defaultMode objc.ID
)

func setup() error {
	if err := cocoa.Load(frameworks...); err != nil {
		return err
	}
	defaultMode = nsString("kCFRunLoopDefaultMode").Send(sel("retain"))
	app := class("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("setActivationPolicy:"), activationPolicyProhibited)
	return nil
}

// pump 让主线程运行循环处理 WebKit 事件，最多 d。
func pump(d time.Duration) {
	until := class("NSDate").Send(sel("dateWithTimeIntervalSinceNow:"), d.Seconds())
	class("NSRunLoop").Send(sel("currentRunLoop")).Send(sel("runMode:beforeDate:"), defaultMode, until)
}

func runPage(ctx context.Context, pageURL, script string) (string, error) {
	setupOnce.Do(func() { setupErr = setup() })
	if setupErr != nil {
		return "", media.Wrap(media.ErrNeedsRuntime, site, setupErr, "can't load the system WebKit")
	}
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))

	u := class("NSURL").Send(sel("URLWithString:"), nsString(pageURL))
	if u == 0 {
		return "", fmt.Errorf("webkit: bad page URL %q", pageURL)
	}
	cfg := class("WKWebViewConfiguration").Send(sel("new"))
	defer cfg.Send(sel("release"))
	cfg.Send(sel("setWebsiteDataStore:"), class("WKWebsiteDataStore").Send(sel("nonPersistentDataStore")))
	cfg.Send(sel("setApplicationNameForUserAgent:"), nsString(safariName))
	view := class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"),
		cocoa.Rect{Size: cocoa.Size{W: 1280, H: 800}}, cfg)
	defer func() {
		view.Send(sel("stopLoading"))
		view.Send(sel("release"))
	}()
	view.Send(sel("loadRequest:"), class("NSURLRequest").Send(sel("requestWithURL:"), u))

	// 风控页常在首次访问时写 Cookie 后整页刷新，脚本随旧页面失效；等新页面加载完再执行。
	for attempt := 1; ; attempt++ {
		if err := waitLoad(ctx, view); err != nil {
			return "", err
		}
		out, replaced, err := call(ctx, view, script)
		if !replaced || attempt == maxAttempts {
			return out, err
		}
	}
}

// waitLoad 等页面加载完成，最多 loadTimeout。
func waitLoad(ctx context.Context, view objc.ID) error {
	loadBy := time.Now().Add(loadTimeout)
	for pump(tick); objc.Send[bool](view, sel("isLoading")) && time.Now().Before(loadBy); pump(tick) {
		if ctx.Err() != nil {
			return ctxErr(ctx)
		}
	}
	return nil
}

// call 在当前页面执行 script。replaced 表示脚本随页面被替换而中断，值得在新页面重试。
func call(ctx context.Context, view objc.ID, script string) (out string, replaced bool, err error) {
	var done bool
	// 超时返回后 WebKit 仍可能回调，故只在回调发生后释放 block。
	block := objc.NewBlock(func(_ objc.Block, value, nsErr objc.ID) {
		done = true
		switch {
		case nsErr != 0:
			err = scriptErr(nsErr)
			replaced = err == nil
		case value == 0:
		case objc.Send[bool](value, sel("isKindOfClass:"), objc.GetClass("NSString")):
			out = goString(value)
		default:
			err = media.Errorf(media.ErrChanged, site, "the page script returned a non-string")
		}
	})
	view.Send(sel("callAsyncJavaScript:arguments:inFrame:inContentWorld:completionHandler:"),
		nsString(script), class("NSDictionary").Send(sel("dictionary")), objc.ID(0),
		class("WKContentWorld").Send(sel("pageWorld")), block)
	for !done {
		if ctx.Err() != nil {
			return "", false, ctxErr(ctx)
		}
		pump(tick)
	}
	block.Release()
	if replaced {
		return "", true, media.Errorf(media.ErrChanged, site, "the page kept reloading")
	}
	return out, false, err
}

// scriptErr 把脚本失败转为错误；脚本随页面被替换而中断时返回 nil，交给调用方在新页面重试。
func scriptErr(nsErr objc.ID) error {
	msg := goString(nsErr.Send(sel("localizedDescription")))
	// JS 异常的原文在 userInfo 里，localizedDescription 只有笼统的一句。
	info := nsErr.Send(sel("userInfo"))
	if m := goString(info.Send(sel("objectForKey:"), nsString("WKJavaScriptExceptionMessage"))); m != "" {
		msg = m
	}
	if msg == msgUnreachable {
		return nil
	}
	return media.Errorf(media.ErrChanged, site, "the page script failed: %s", msg)
}

func ctxErr(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return media.Errorf(media.ErrNetwork, site, "the page didn't answer within %s", jobTimeout)
	}
	return ctx.Err()
}

var (
	sel      = cocoa.Sel
	class    = cocoa.Class
	nsString = cocoa.NSString
	goString = cocoa.GoString
)
