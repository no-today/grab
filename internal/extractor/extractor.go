// extractor 模块的插件契约。
// 每个站点包实现 Extractor 并导出，由 sites/all 列入注册表；站点之间零依赖。
package extractor

import (
	"context"
	"net/url"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/jsrt"
	"github.com/no-today/grab/internal/media"
)

// Extractor 是一个站点的解析器。
// Match 只做 URL 形态判断，不发网络请求；Extract 负责全部网络交互。
type Extractor interface {
	Name() string
	Match(u *url.URL) bool
	Extract(ctx context.Context, env *Env, u *url.URL) (*media.Media, error)
}

// Env 是提取器可用的全部外部能力。可选能力为 nil 时，提取器降级或返回 ErrNeedsRuntime。
type Env struct {
	HTTP *httpx.Client
	JS   jsrt.Runtime // 可选：JS 运行时
	Page PageRunner   // 可选：浏览器层
	// Backup 是站点解析器之外的后备，由 Registry 在解析失败时调用，提取器自身不用。可选。
	Backup Backup
	// Limit 是调用方至多使用的列表条目数，0 为全部。提取器据此提前停止翻页，返回更多也可以，由调用方截断。
	Limit int
	// Resolve 把嵌入页面（如 iframe）交还注册表重新解析。由 Registry 注入。
	Resolve func(ctx context.Context, rawURL string) (*media.Media, error)
}

// Backup 是能独立解析链接的外部工具，由 internal/ytdlp 实现。limit 为 0 时取列表全部条目。
type Backup interface {
	Name() string
	Extract(ctx context.Context, rawURL string, limit int) (*media.Media, error)
}

// PageRunner 在真实浏览器中打开 pageURL，并在页面上下文执行 script，返回其字符串结果。
// 该能力服务两类场景：借页面自身风控 SDK 完成请求签名（抖音），以及动态页面嗅探。
type PageRunner interface {
	Run(ctx context.Context, pageURL, script string) (string, error)
}
