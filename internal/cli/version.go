// --version 的版本号来自 Go 写入二进制的构建信息，发布时只需打标签。
package cli

import (
	"cmp"
	"runtime/debug"
)

func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(devel)"
	}
	return cmp.Or(info.Main.Version, "(devel)")
}
