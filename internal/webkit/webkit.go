// webkit 模块是浏览器层：在系统 WebKit 的真实页面里执行脚本，实现 extractor.PageRunner。
// WebKit 只能在主线程运行，所以 cmd/grab 经 Main 把主线程交给本包，CLI 在其他 goroutine 运行。
package webkit

import (
	"sync/atomic"
	"time"
)

const (
	site = "WebKit"
	// jobTimeout 限定一次 Run 的总时长，包括页面加载与脚本执行。
	jobTimeout = 45 * time.Second
	// loadTimeout 之后不再等页面加载完成，直接执行脚本：单页应用可能一直处于加载中。
	loadTimeout = 20 * time.Second
)

// serving 在 Main 接管主线程后为 true；只有此时 Run 才有线程可用。
var serving atomic.Bool

// Runner 在系统 WebKit 中打开页面并执行脚本。
type Runner struct{}

// Page 返回浏览器层；Main 未运行或平台不支持时返回 nil。
func Page() *Runner {
	if !serving.Load() {
		return nil
	}
	return &Runner{}
}
