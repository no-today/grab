package all

import (
	"testing"

	"github.com/no-today/grab/internal/extractor"
)

// 锁定每个站点认领的 URL 形态；站点 Match 回归时此表先失败。
func TestRouting(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":                              "YouTube",
		"youtu.be/dQw4w9WgXcQ":                                                     "YouTube",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                               "YouTube",
		"https://www.youtube.com/playlist?list=PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI": "YouTube",
		"https://www.youtube.com/@RickAstleyYT/videos":                             "YouTube",
		"https://www.youtube.com/feed/trending":                                    "Generic",
		"https://m.youtube.com/embed/dQw4w9WgXcQ?start=3":                          "YouTube",
		"https://www.bilibili.com/video/BV1GJ411x7h7?p=2":                          "Bilibili",
		"https://www.bilibili.com/video/av170001":                                  "Bilibili",
		"https://www.bilibili.com/bangumi/play/ep285894":                           "Bilibili",
		"https://b23.tv/abc123":                                                    "Bilibili",
		"https://www.douyin.com/video/7639599472460626801":                         "Douyin",
		"https://www.douyin.com/jingxuan?modal_id=76395994724":                     "Douyin",
		"https://v.douyin.com/iRNBho6u/":                                           "Douyin",
		"https://www.tiktok.com/@scout2015/video/671833539084":                     "TikTok",
		"https://vm.tiktok.com/ZMabc/":                                             "TikTok",
		"https://www.youtube.com/@channel":                                         "YouTube",
		"https://www.bilibili.com/":                                                "Generic",
		"https://example.com/a.m3u8":                                               "Generic",
		"https://x.com/elonmusk/status/1585341984679469056":                        "X",
		"https://twitter.com/elonmusk/status/1585341984679469056/video/1":          "X",
		"https://mobile.twitter.com/i/web/status/1585341984679469056":              "X",
		"https://x.com/i/status/1585341984679469056":                               "X",
		"https://x.com/elonmusk":                                                   "Generic",
	}
	reg := Registry()
	for raw, want := range cases {
		u, err := extractor.ParseURL(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got := reg.Find(u).Name(); got != want {
			t.Errorf("%s routed to %s, want %s", raw, got, want)
		}
	}
}

// 站点名用于缓存路径与 --json 输出，必须唯一。
func TestSiteNamesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Registry().Describe() {
		if seen[s] {
			t.Errorf("duplicate site %s", s)
		}
		seen[s] = true
	}
}
