package webkit

import (
	"context"
	"runtime"
)

// 包初始化运行在主 goroutine 上，锁定后主 goroutine 独占主线程，留给 Main 服务 WebKit。
func init() { runtime.LockOSThread() }

// calls 把任务送到主线程执行。
var calls = make(chan func())

// Main 在 goroutine 中执行 run，主线程依次执行 Run 送来的任务，run 返回即结束。
func Main(run func() int) int {
	serving.Store(true)
	done := make(chan int, 1)
	go func() { done <- run() }()
	for {
		select {
		case code := <-done:
			return code
		case f := <-calls:
			f()
		}
	}
}

// Run 打开 pageURL，在页面上下文中把 script 当作 async 函数体执行（可 await、以 return 返回），返回其字符串结果。
func (*Runner) Run(ctx context.Context, pageURL, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	type result struct {
		out string
		err error
	}
	res := make(chan result, 1)
	job := func() {
		out, err := runPage(ctx, pageURL, script)
		res <- result{out, err}
	}
	select {
	case calls <- job:
	case <-ctx.Done():
		return "", ctxErr(ctx)
	}
	r := <-res
	return r.out, r.err
}
