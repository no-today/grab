//go:build live

// 站点健康巡检：对真实站点匿名解析固定样本，再取一小段流，及早发现站点改版。由 make health 运行，不进 make check。
package all

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/jsrt"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/webkit"
	"github.com/no-today/grab/internal/ytdlp"
)

const (
	sampleTimeout = 90 * time.Second
	probeBytes    = 64 << 10
)

// sample 是一条长期公开的链接。删除或失效时换一条，不要放宽检查。
type sample struct {
	name, url string
	list      bool   // 应展开为列表，只检查条目
	subs      bool   // 应带可取回的字幕
	format    string // 指定要取的格式，空则按默认规则取最高画质
	needsJS   bool   // 该格式要靠本机 JS 运行时解密
}

var samples = []sample{
	{name: "YouTube/video", url: "https://www.youtube.com/watch?v=zjkBMFhNj_g", subs: true},
	// 18 只由 tv_samsung 给出，地址要解密；默认选中的 visionOS 流会掩盖求解脚本失效。
	{name: "YouTube/solver", url: "https://www.youtube.com/watch?v=jNQXAC9IVRw", format: "18", needsJS: true},
	{name: "YouTube/channel", url: "https://www.youtube.com/@TED", list: true},
	// 选海外也能看的稿件：有版权地区限制的，B 站对海外 IP 答 -404，与已删除无法区分。
	{name: "Bilibili/video", url: "https://www.bilibili.com/video/av170001?p=2"},
	{name: "Bilibili/parts", url: "https://www.bilibili.com/video/av170001", list: true},
	{name: "Bilibili/bangumi", url: "https://www.bilibili.com/bangumi/play/ep285894"},
	{name: "Douyin/video", url: "https://www.douyin.com/video/6961737553342991651"},
	{name: "TikTok/video", url: "https://www.tiktok.com/@scout2015/video/6718335390845095173"},
	{name: "X/video", url: "https://x.com/elonmusk/status/1585341984679469056"},
	{name: "X/videos", url: "https://x.com/UltimaShadowX/status/1577719286659006464", list: true},
	{name: "Generic/page", url: "https://www.w3schools.com/html/html5_video.asp"},
}

// environmental 是本机或网络造成的失败，说明不了站点是否改版，记为跳过。
var environmental = []media.Code{media.ErrNetwork, media.ErrGeoBlocked, media.ErrRateLimited, media.ErrNeedsRuntime}

// TestMain 与 cmd/grab 相同：主线程交给浏览器层，抖音可能用到。
func TestMain(m *testing.M) { os.Exit(webkit.Main(m.Run)) }

func TestLive(t *testing.T) {
	reg := Registry()
	for _, s := range samples {
		t.Run(s.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), sampleTimeout)
			defer cancel()
			env := liveEnv(t)
			if s.needsJS && env.JS == nil {
				t.Skip("no JavaScript runtime")
			}
			m, err := reg.Extract(ctx, env, s.url)
			check(t, "extract", err)
			if want, _, _ := strings.Cut(s.name, "/"); m.Site != want {
				t.Errorf("site %q, want %q", m.Site, want)
			}
			if m.Title == "" {
				t.Error("no title")
			}
			if s.list {
				if !m.IsList() {
					t.Error("not a list")
				}
				return
			}
			fetchable(ctx, t, env, m, s)
		})
	}
}

// fetchable 检查选中的流与首条字幕能取到内容。
func fetchable(ctx context.Context, t *testing.T, env extractor.Env, m *media.Media, s sample) {
	t.Helper()
	plan, err := download.Select(m, download.Spec{Format: s.format})
	check(t, "select", err)
	for _, f := range []*media.Format{plan.Video, plan.Audio} {
		if f != nil {
			check(t, "stream "+f.ID, probe(ctx, env.HTTP, m, f))
		}
	}
	if !s.subs {
		return
	}
	if len(m.Subtitles) == 0 {
		t.Fatal("no subtitles")
	}
	d := download.Downloader{HTTP: env.HTTP}
	body, err := d.FetchSubtitle(ctx, m, m.Subtitles[0])
	check(t, "subtitle", err)
	if !strings.Contains(body, "-->") {
		t.Error("subtitle has no cues")
	}
}

// TestLiveBackup 检查后备工具给出的地址与字幕能由 grab 自己取到。
func TestLiveBackup(t *testing.T) {
	tool := ytdlp.Detect("")
	if tool == nil {
		t.Skip("yt-dlp is not installed")
	}
	reg := Registry()
	for _, s := range []sample{
		{name: "YouTube", url: "https://www.youtube.com/watch?v=zjkBMFhNj_g", subs: true},
		{name: "Dailymotion", url: "https://www.dailymotion.com/video/x5kesuj"},
	} {
		t.Run(s.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), sampleTimeout)
			defer cancel()
			env := liveEnv(t)
			env.Backup = tool
			m, err := reg.Backup(ctx, env, s.url)
			check(t, "extract", err)
			if m.Site != s.name || m.Title == "" {
				t.Errorf("site %q, title %q", m.Site, m.Title)
			}
			fetchable(ctx, t, env, m, s)
		})
	}
}

// liveEnv 不装后备（否则自研解析器失效会被掩盖），也不读配置与浏览器登录状态：巡检看的是匿名用户的体验。每条样本用新的 Cookie 罐。
func liveEnv(t *testing.T) extractor.Env {
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	env := extractor.Env{HTTP: c, Limit: 1}
	if rt := jsrt.Detect(); rt != nil {
		env.JS = rt
	}
	if p := webkit.Page(); p != nil {
		env.Page = p
	}
	return env
}

func check(t *testing.T, stage string, err error) {
	t.Helper()
	switch code := media.CodeOf(err); {
	case err == nil:
	case slices.Contains(environmental, code):
		t.Skipf("%s: %s: %v", stage, code, err)
	default:
		t.Fatalf("%s: %s: %v", stage, code, err)
	}
}

// probe 取流的开头，确认地址有效且内容是媒体而不是错误页。
func probe(ctx context.Context, c *httpx.Client, m *media.Media, f *media.Format) error {
	h := m.HeadersFor(f)
	if f.Protocol == media.HTTPS {
		h["Range"] = "bytes=0-65535"
	}
	resp, err := c.Send(ctx, httpx.Req{URL: f.URL, Header: h})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	head, err := io.ReadAll(io.LimitReader(resp.Body, probeBytes))
	if err != nil {
		return media.Wrap(media.ErrNetwork, m.Site, err, "read stream")
	}
	switch kind := http.DetectContentType(head); {
	case len(head) == 0:
		return media.Errorf(media.ErrChanged, m.Site, "the stream is empty")
	case f.Protocol == media.HLS && !bytes.HasPrefix(head, []byte("#EXTM3U")):
		return media.Errorf(media.ErrChanged, m.Site, "not an HLS playlist")
	case f.Protocol == media.HTTPS && strings.HasPrefix(kind, "text/"):
		return media.Errorf(media.ErrChanged, m.Site, "the stream is %s, not media", kind)
	}
	return nil
}
