package youtube

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

func TestIsListURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.youtube.com/playlist?list=PLx":  true,
		"https://www.youtube.com/@handle":            true,
		"https://www.youtube.com/@handle/videos":     true,
		"https://www.youtube.com/channel/UCabc":      true,
		"https://www.youtube.com/c/name":             true,
		"https://www.youtube.com/user/name":          true,
		"https://www.youtube.com/channel":            false,
		"https://www.youtube.com/":                   false,
		"https://www.youtube.com/feed/subscriptions": false,
	} {
		u, _ := url.Parse(raw)
		if got := isListURL(u); got != want {
			t.Errorf("%s: got %v", raw, got)
		}
	}
}

func TestContinuation(t *testing.T) {
	for name, doc := range map[string]string{
		"view model": `{"contents":[{"menu":{"continuationCommand":{"token":"MENU"}}},
			{"continuationItemViewModel":{"continuationCommand":{"innertubeCommand":{"continuationCommand":{"token":"NEXT"}}}}}]}`,
		"renderer": `{"contents":[{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"NEXT"}}}}]}`,
	} {
		v, err := scrape.Decode(doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := continuation(v); got != "NEXT" {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestCollectStopsAtLimit(t *testing.T) {
	// 每页 2 条，共 3 页。
	page := func(n int) any {
		more := ""
		if n < 3 {
			more = fmt.Sprintf(`,{"continuationItemViewModel":{"token":"%d"}}`, n+1)
		}
		v, err := scrape.Decode(fmt.Sprintf(`{"contents":[
			{"lockupViewModel":{"contentType":"LOCKUP_CONTENT_TYPE_VIDEO","contentId":"video-%[1]d-aaa"}},
			{"lockupViewModel":{"contentType":"LOCKUP_CONTENT_TYPE_VIDEO","contentId":"video-%[1]d-bbb"}}%[2]s]}`, n, more))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ limit, entries, fetched int }{
		{0, 6, 2}, {1, 1, 0}, {2, 2, 0}, {3, 3, 1}, {10, 6, 2},
	} {
		fetched := 0
		got, err := collect(page(1), c.limit, func(string) (any, error) {
			fetched++
			return page(fetched + 1), nil
		})
		if err != nil || len(got) != c.entries || fetched != c.fetched {
			t.Errorf("limit %d: %d entries after %d more pages, err %v; want %d after %d", c.limit, len(got), fetched, err, c.entries, c.fetched)
		}
	}
}

func TestListKeepsNetworkErrors(t *testing.T) {
	c, err := httpx.New(httpx.Options{Proxy: "http://127.0.0.1:1"}) // 没有服务监听，等同断网
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"https://www.youtube.com/@handle", "https://www.youtube.com/playlist?list=PLx"} {
		u, _ := url.Parse(raw)
		if _, err := list(t.Context(), c, u, 0); media.CodeOf(err) != media.ErrNetwork {
			t.Errorf("%s: got %v, want a network error", raw, err)
		}
	}
}
