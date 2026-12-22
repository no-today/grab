module: internal/httpx/
level: L2
parent: /CLAUDE.md
members:
  client.go: Client.Send 默认桌面 UA，超时、连接中断与 5xx 指数退避，最多尝试 3 次，耗尽报 network；报错不含完整地址；Req.Anonymous 不带也不保存 Cookie；非 2xx 的错误链上保留 StatusError，401/404/410/429/451 外包对应 media.Code，其余 4xx 由站点映射；Text/JSON/Expand/Cookie/SetCookie；代理取自 Options 或环境变量；Options.Log 以 Debug 级记录请求
  cookies.go: Netscape 格式 Cookie 文件解析，识别 #HttpOnly_ 前缀；fill 把文件与 Options.Cookies 按主机灌入 Cookie 罐，Domain 以点开头为域 Cookie
