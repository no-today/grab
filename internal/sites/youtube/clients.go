// youtube 模块的 Innertube 客户端身份表。
// YouTube 风控变化时优先只改此表；数据对齐 yt-dlp 2026.12.12。
package youtube

// client 是一个 Innertube 客户端身份。needsJS 为真时其流地址带 sig/n 挑战，需要播放器 JS 求解。
type client struct {
	key     string
	id      int // X-YouTube-Client-Name
	name    string
	version string
	ua      string
	extra   map[string]any // 合入 context.client 的设备字段
	needsJS bool
	// signIn 为真时随请求带登录授权头；不支持登录的客户端带上它会被拒（HTTP 400）。
	signIn bool
}

var (
	tvSamsung = client{
		key: "tv_samsung", id: 7, name: "TVHTML5", version: "5.20260707",
		ua: "Mozilla/5.0 (SMART-TV; Linux; Tizen 2.4.0) AppleWebKit/538.1 (KHTML, like Gecko) Version/2.4.0 TV Safari/538.1",
		extra: map[string]any{
			"deviceMake": "Samsung", "deviceModel": "UKS9800",
			"osName": "Tizen", "osVersion": "2.4.0",
		},
		needsJS: true,
		signIn:  true,
	}
	visionOS = client{
		key: "visionos", id: 101, name: "VISIONOS", version: "1.02",
		ua: "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15",
		extra: map[string]any{
			"deviceMake": "Apple", "deviceModel": "RealityDevice17,1",
			"osName": "visionOS", "osVersion": "26.5.23O471",
		},
	}
	tvDowngraded = client{
		key: "tv_downgraded", id: 7, name: "TVHTML5", version: "5.20260707",
		ua:      "Mozilla/5.0 (ChromiumStylePlatform) Cobalt/Version",
		needsJS: true,
		signIn:  true,
	}
	web = client{
		key: "web", id: 1, name: "WEB", version: "2.20260708.00.00",
		ua:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Safari/605.1.15,gzip(gfe)",
		needsJS: true,
		signIn:  true,
	}
)

// 按顺序尝试；前一个客户端已给出的 itag 不再被后续客户端覆盖。
// 登录序列以 tv_downgraded 承接会员与年龄限制内容，它对部分视频答「需重新加载」时由 visionOS（不带登录）、tv_samsung 兜底。
// web 用于 browse 与补全元数据，不取流：其 player 应答只有 SABR 流，缺 PO token 无法直取。
var (
	anonClients   = []client{visionOS, tvSamsung}
	authedClients = []client{tvDowngraded, visionOS, tvSamsung}
)
