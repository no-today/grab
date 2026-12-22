// x 模块的接口层：以网页访客身份调用 X 网页端自己使用的 GraphQL 接口，取一条推文。
// X 改接口时优先只改此文件；端点与 features 对齐 yt-dlp 2026.12.12。
package x

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

const (
	guestAPI = "https://api.x.com/1.1/guest/activate.json"
	tweetAPI = "https://x.com/i/api/graphql/2ICDjqPd81tulZcYrtpTuQ/TweetResultByRestId"
	// bearer 是网页端脚本里的公开常量，所有访客相同，不是密钥。
	bearer = "Bearer AAAAAAAAAAAAAAAAAAAAANRILgAAAAAAnNwIzUejRCOuH5E6I8xnZz4puTs%3D1Zv7ttfk8LF81IUq16cHjhLTvJu4FA33AGWWjCpTnA"
	// features 缺项时接口报错，取值不影响媒体字段。
	features = `{"creator_subscriptions_tweet_preview_api_enabled":true,"tweetypie_unmention_optimization_enabled":true,` +
		`"responsive_web_edit_tweet_api_enabled":true,"graphql_is_translatable_rweb_tweet_is_translatable_enabled":true,` +
		`"view_counts_everywhere_api_enabled":true,"longform_notetweets_consumption_enabled":true,` +
		`"responsive_web_twitter_article_tweet_consumption_enabled":false,"tweet_awards_web_tipping_enabled":false,` +
		`"freedom_of_speech_not_reach_fetch_enabled":true,"standardized_nudges_misinfo":true,` +
		`"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled":true,` +
		`"longform_notetweets_rich_text_read_enabled":true,"longform_notetweets_inline_media_enabled":true,` +
		`"responsive_web_graphql_exclude_directive_enabled":true,"verified_phone_label_enabled":false,` +
		`"responsive_web_media_download_video_enabled":false,"responsive_web_graphql_skip_user_profile_image_extensions_enabled":false,` +
		`"responsive_web_graphql_timeline_navigation_enabled":true,"responsive_web_enhance_cards_enabled":false}`
)

// fetchTweet 领取访客令牌并取回推文应答。请求不带登录 Cookie：登录态与访客令牌混用会被拒。
func fetchTweet(ctx context.Context, c *httpx.Client, id string) (any, error) {
	h := map[string]string{"Authorization": bearer}
	var guest any
	if err := call(ctx, c, httpx.Req{Method: "POST", URL: guestAPI, Header: h}, &guest); err != nil {
		return nil, err
	}
	token := scrape.Str(guest, "guest_token")
	if token == "" {
		return nil, media.Errorf(media.ErrChanged, site, "X gave no guest token")
	}
	vars, err := json.Marshal(map[string]any{"tweetId": id, "withCommunity": false, "includePromotedContent": false, "withVoice": false})
	if err != nil {
		return nil, err
	}
	q := url.Values{"variables": {string(vars)}, "features": {features}, "fieldToggles": {`{"withArticleRichContentState":false}`}}
	var resp any
	err = call(ctx, c, httpx.Req{URL: tweetAPI + "?" + q.Encode(), Header: map[string]string{"Authorization": bearer, "x-guest-token": token}}, &resp)
	return resp, err
}

// call 发出匿名请求。推文不存在时接口仍答 200，故 400、403、404 都说明接口本身变了，归为 site_changed 以便启用后备。
func call(ctx context.Context, c *httpx.Client, r httpx.Req, out any) error {
	r.Anonymous = true
	err := c.JSON(ctx, r, out)
	if se, ok := errors.AsType[*httpx.StatusError](err); ok && (se.Status == 400 || se.Status == 403 || se.Status == 404) {
		return media.Wrap(media.ErrChanged, site, err, "X refused the request")
	}
	return err
}

// unwrap 从应答中取出推文，并把 X 不展示的原因映射为分类错误。
func unwrap(resp any) (any, error) {
	if scrape.Get(resp, "data", "tweetResult") == nil {
		return nil, media.Errorf(media.ErrChanged, site, "unexpected answer: %s", scrape.Str(resp, "errors", 0, "message"))
	}
	r := scrape.Get(resp, "data", "tweetResult", "result")
	switch scrape.Str(r, "__typename") {
	case "Tweet":
		return r, nil
	case "TweetWithVisibilityResults":
		return scrape.Get(r, "tweet"), nil
	case "TweetTombstone":
		return nil, media.Errorf(media.ErrLoginRequired, site, "%s: %s", needsSignIn, scrape.Str(r, "tombstone", "text", "text"))
	case "TweetUnavailable":
		reason := scrape.Str(r, "reason")
		switch reason {
		case "NsfwLoggedOut", "NsfwViewerHasNoStatedAge", "Protected":
			return nil, media.Errorf(media.ErrLoginRequired, site, "%s: %s", needsSignIn, reason)
		}
		return nil, media.Errorf(media.ErrNotFound, site, "this post is unavailable: %s", reason)
	case "":
		return nil, media.Errorf(media.ErrNotFound, site, "this post does not exist or was deleted")
	}
	return nil, media.Errorf(media.ErrChanged, site, "unknown kind of post %s", scrape.Str(r, "__typename"))
}

const needsSignIn = "X shows this post only to signed-in viewers, which grab does not support yet"
