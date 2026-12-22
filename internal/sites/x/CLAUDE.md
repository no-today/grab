module: internal/sites/x/
level: L2
parent: internal/sites/CLAUDE.md
members:
  x.go: 入口；匹配 x.com、twitter.com 的 /status/<ID>[/video|photo/N]；一个视频或 GIF 成 Formats（MP4 直链按分辨率 + HLS），多个视频展开为 /video/N 条目，只有图片成 Images（name=orig 原图）
  api.go: 接口层；领取访客令牌后请求网页端 GraphQL TweetResultByRestId，匿名、不带登录 Cookie；接口拒绝归为 site_changed 以启用后备；unwrap 把不可见的推文映射为 login_required 或 not_found
