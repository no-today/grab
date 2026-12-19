module: internal/webkit/
level: L2
parent: /CLAUDE.md
members:
  webkit.go: 浏览器层的平台无关部分；Runner 实现 extractor.PageRunner；Page 仅在 Main 接管主线程后返回非空；任务总时限与加载时限
  main_darwin.go: 包初始化锁定主线程；Main 在 goroutine 运行 CLI，主线程逐个执行 Run 送来的任务；Run 把任务送上主线程并等结果
  page_darwin.go: 经 cocoa（purego）调 AppKit 与 WebKit（不需要 cgo），首次使用时加载；每个任务新建不落盘的 WKWebView，等加载后以 callAsyncJavaScript 在页面世界执行 async 函数体；页面被替换（风控刷新）时在新页面重试；脚本异常与非字符串结果报 site_changed，超时报 network
  other.go: 非 macOS：Main 直接运行，Page 恒为 nil
