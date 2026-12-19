// sites 模块的装配点：唯一一处列出全部站点。
// 新增站点在 Registry 的切片里加一项；顺序即路由顺序，兜底解析器放在最后。
package all

import (
	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/sites/bilibili"
	"github.com/no-today/grab/internal/sites/douyin"
	"github.com/no-today/grab/internal/sites/generic"
	"github.com/no-today/grab/internal/sites/tiktok"
	"github.com/no-today/grab/internal/sites/x"
	"github.com/no-today/grab/internal/sites/youtube"
)

// Registry 返回装配好全部站点的注册表。
func Registry() *extractor.Registry {
	return extractor.NewRegistry([]extractor.Extractor{
		youtube.Extractor,
		bilibili.Extractor,
		douyin.Extractor,
		tiktok.Extractor,
		x.Extractor,
	}, generic.Extractor)
}
