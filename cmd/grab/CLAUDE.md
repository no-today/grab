module: cmd/grab/
level: L2
parent: /CLAUDE.md
members:
  main.go: 进程入口；主线程交给 webkit.Main 服务浏览器层，其中以 sites/all.Registry() 运行 cli.Run，以其返回值退出
