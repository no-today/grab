// youtube 模块的播放器 JS 层。
// 定位当前播放器版本、提取 signatureTimestamp、批量求解 sig/n 挑战。
package youtube

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/sites/youtube/ejs"
)

const (
	iframeAPI = "https://www.youtube.com/iframe_api"
	// TV 播放器体积小、挑战函数稳定；与 yt-dlp 默认变体一致。
	playerPath = "/tv-player-ias.vflset/tv-player-ias.js"
)

var (
	playerIDRe = regexp.MustCompile(`player\\?/([0-9a-fA-F]{8})\\?/`)
	stsRe      = regexp.MustCompile(`(?:signatureTimestamp|sts)\s*:\s*([0-9]{5,8})`)
)

type player struct {
	code string
	sts  int
}

func loadPlayer(ctx context.Context, c *httpx.Client) (*player, error) {
	api, err := c.Text(ctx, httpx.Req{URL: iframeAPI})
	if err != nil {
		return nil, err
	}
	m := playerIDRe.FindStringSubmatch(api)
	if m == nil {
		return nil, media.Errorf(media.ErrChanged, site, "iframe_api names no player version")
	}
	code, err := c.Text(ctx, httpx.Req{URL: "https://www.youtube.com/s/player/" + m[1] + playerPath})
	if err != nil {
		return nil, err
	}
	p := &player{code: code}
	if s := stsRe.FindStringSubmatch(code); s != nil {
		p.sts, _ = strconv.Atoi(s[1])
	}
	return p, nil
}

func errNoRuntime() error {
	return media.Errorf(media.ErrNeedsRuntime, site,
		"decoding stream addresses needs a JavaScript runtime: install bun, deno or node")
}

// solve 把 n 与 sig 挑战一次性交给 JS 运行时，返回 挑战→答案。
func (p *player) solve(ctx context.Context, env *extractor.Env, nChal, sigChal []string) (n, sig map[string]string, err error) {
	if env.JS == nil {
		return nil, nil, errNoRuntime()
	}
	var reqs []ejs.Request
	if len(nChal) > 0 {
		reqs = append(reqs, ejs.Request{Type: "n", Challenges: nChal})
	}
	if len(sigChal) > 0 {
		reqs = append(reqs, ejs.Request{Type: "sig", Challenges: sigChal})
	}
	if len(reqs) == 0 {
		return nil, nil, nil
	}
	script, err := ejs.Script(p.code, reqs)
	if err != nil {
		return nil, nil, err
	}
	out, err := env.JS.Run(ctx, script)
	if err != nil {
		return nil, nil, media.Wrap(media.ErrChanged, site, err, "player challenge solver failed")
	}
	var res ejs.Output
	if err := json.Unmarshal([]byte(lastJSONLine(out)), &res); err != nil {
		return nil, nil, media.Wrap(media.ErrChanged, site, err, "player challenge solver gave no JSON")
	}
	if res.Type == "error" {
		return nil, nil, media.Errorf(media.ErrChanged, site, "player challenge solver: %s", res.Error)
	}
	for i, r := range res.Responses {
		if i >= len(reqs) {
			break
		}
		if r.Type != "result" {
			return nil, nil, media.Errorf(media.ErrChanged, site, "%s challenge: %s", reqs[i].Type, firstLine(r.Error))
		}
		if reqs[i].Type == "n" {
			n = r.Data
		} else {
			sig = r.Data
		}
	}
	return n, sig, nil
}

func lastJSONLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "{") {
			return lines[i]
		}
	}
	return s
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
