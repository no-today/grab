module: internal/sites/
level: L2
parent: /CLAUDE.md
members:
  all/: 装配点，Registry() 按顺序列出全部站点，generic 为兜底
  youtube/: Innertube 多客户端 player 请求，ejs 求解 sig/n；播放列表与频道展开
  bilibili/: WBI 签名 API，普通稿件、多 P、番剧
  douyin/: 分享页 SSR，无数据时经 Env.Page 在 douyin.com 页面内取详情
  tiktok/: rehydration 数据，WAF 工作量证明求解
  x/: syndication 接口免登录取推文视频、GIF、图片
  generic/: 兜底静态嗅探
add_site: 新建 sites/<name>/ 包，导出 var Extractor 实现 extractor.Extractor；在 all/all.go 的 Registry 切片加一项；在 all/routing_test.go 追加 URL 用例；在 all/live_test.go 追加巡检样本
