module: internal/sites/x/
level: L2
parent: internal/sites/CLAUDE.md
members:
  x.go: 入口；匹配 x.com、twitter.com 的 /status/<ID>[/video|photo/N]；请求 cdn.syndication.twimg.com/tweet-result 取推文 JSON；一个视频或 GIF 成 Formats（MP4 直链按分辨率 + HLS），多个视频展开为 /video/N 条目，只有图片成 Images（name=orig 原图）；TweetTombstone 报 login_required
  token.go: syndication token，复刻 V8 Number.toString(36)，与官方嵌入组件一致
