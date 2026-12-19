// youtube 模块的列表展开器。
// 播放列表与频道地址经 browse 接口分页取视频，凑够调用方要的条数即停，产出只含 Entries 的 Media；频道取其上传列表 UU…。
package youtube

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

// maxPages 约束分页次数（每页约 100 条），防止 continuation 异常时无限循环。
const maxPages = 500

// channelRoots 是频道地址的首段路径；@handle 单独识别。
var channelRoots = []string{"channel", "c", "user"}

// isListURL 识别 ?list=、/@handle、/channel/UC…、/c/名、/user/名。
func isListURL(u *url.URL) bool {
	if u.Query().Get("list") != "" {
		return true
	}
	parts := pathParts(u)
	return strings.HasPrefix(parts[0], "@") || (len(parts) >= 2 && slices.Contains(channelRoots, parts[0]))
}

func pathParts(u *url.URL) []string { return strings.Split(strings.Trim(u.Path, "/"), "/") }

// list 把播放列表或频道展开为条目，limit 为 0 时取全部。
func list(ctx context.Context, c *httpx.Client, u *url.URL, limit int) (*media.Media, error) {
	browseID, err := browseTarget(ctx, c, u)
	if err != nil {
		return nil, err
	}
	resp, err := innertube(ctx, c, web, "browse", map[string]any{"browseId": browseID}, "", "")
	if se, ok := errors.AsType[*httpx.StatusError](err); ok && se.Status == 400 {
		return nil, media.Errorf(media.ErrNotFound, site, "no playlist or channel at %s", u)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: browse: %w", site, err)
	}
	if alert := scrape.Str(resp, "alerts", 0, "alertRenderer", "text", "runs", 0, "text"); alert != "" && scrape.Get(resp, "contents") == nil {
		return nil, media.Errorf(media.ErrNotFound, site, "%s", alert)
	}
	m := &media.Media{
		ID:     strings.TrimPrefix(browseID, "VL"),
		Title:  scrape.Str(resp, "metadata", "playlistMetadataRenderer", "title"),
		Author: scrape.Str(resp, "header", "playlistHeaderRenderer", "ownerText", "runs", 0, "text"),
	}
	m.Entries, err = collect(resp, limit, func(token string) (any, error) {
		return innertube(ctx, c, web, "browse", map[string]any{"continuation": token}, "", "")
	})
	if err != nil {
		return nil, fmt.Errorf("%s: browse continuation: %w", site, err)
	}
	if len(m.Entries) == 0 {
		return nil, media.Errorf(media.ErrNotFound, site, "the list has no public videos")
	}
	return m, nil
}

// collect 从首页起收集视频条目，经 next 按令牌取后续页；limit 大于 0 时凑够即停。
func collect(resp any, limit int, next func(token string) (any, error)) ([]media.Entry, error) {
	var entries []media.Entry
	seen := map[string]bool{}
	for page := 1; ; page++ {
		for _, lk := range scrape.Find(resp, "lockupViewModel") {
			id := scrape.Str(lk, "contentId")
			if scrape.Str(lk, "contentType") != "LOCKUP_CONTENT_TYPE_VIDEO" || !idRe.MatchString(id) || seen[id] {
				continue
			}
			seen[id] = true
			entries = append(entries, media.Entry{
				URL:   origin + "/watch?v=" + id,
				Title: scrape.Str(lk, "metadata", "lockupMetadataViewModel", "title", "content"),
			})
			if limit > 0 && len(entries) == limit {
				return entries, nil
			}
		}
		token := continuation(resp)
		if token == "" || page == maxPages {
			return entries, nil
		}
		var err error
		if resp, err = next(token); err != nil {
			return nil, err
		}
	}
}

// browseTarget 把地址映射为 browse 的 browseId：列表为 VL+列表 ID，频道为 VL+上传列表 UU…。
func browseTarget(ctx context.Context, c *httpx.Client, u *url.URL) (string, error) {
	if l := u.Query().Get("list"); l != "" {
		return "VL" + l, nil
	}
	parts := pathParts(u)
	channel := ""
	if parts[0] == "channel" && strings.HasPrefix(parts[1], "UC") {
		channel = parts[1]
	} else {
		root := parts[:1] // /@handle，忽略 /videos 等分页签
		if !strings.HasPrefix(parts[0], "@") {
			root = parts[:2] // /c/名、/user/名；isListURL 已保证至少两段
		}
		resp, err := innertube(ctx, c, web, "navigation/resolve_url", map[string]any{"url": origin + "/" + strings.Join(root, "/")}, "", "")
		if err != nil {
			return "", fmt.Errorf("%s: resolve channel: %w", site, err) // 保留 httpx 的分类：频道不存在为 404，断网为 network
		}
		channel = scrape.Str(resp, "endpoint", "browseEndpoint", "browseId")
	}
	if !strings.HasPrefix(channel, "UC") {
		return "", media.Errorf(media.ErrNotFound, site, "no channel at %s", u)
	}
	return "VLUU" + channel[2:], nil
}

// continuationNodes 是列表末尾「加载更多」节点的键名：旧版 Renderer 与新版 ViewModel 并存。
var continuationNodes = []string{"continuationItemViewModel", "continuationItemRenderer"}

// continuation 取下一页令牌。只在「加载更多」节点内查找，避开菜单命令里的同名字段。
func continuation(resp any) string {
	for _, key := range continuationNodes {
		for _, node := range scrape.Find(resp, key) {
			for _, t := range scrape.Find(node, "token") {
				if s, ok := t.(string); ok && s != "" {
					return s
				}
			}
		}
	}
	return ""
}
