// 进程入口。
// 只做装配：主线程交给 webkit.Main 服务浏览器层，CLI 取 sites/all 的注册表在其中运行，以其返回值退出。
package main

import (
	"os"

	"github.com/no-today/grab/internal/cli"
	"github.com/no-today/grab/internal/sites/all"
	"github.com/no-today/grab/internal/webkit"
)

func main() {
	os.Exit(webkit.Main(func() int {
		return cli.Run(all.Registry(), os.Args[1:], os.Stdout, os.Stderr)
	}))
}
