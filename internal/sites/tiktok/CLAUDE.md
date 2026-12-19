module: internal/sites/tiktok/
level: L2
parent: internal/sites/CLAUDE.md
members:
  tiktok.go: 入口；vm/vt 短链展开；取视频页，WAF 挑战最多连续求解 3 轮，重定向到 /status?status=7 报 geo_blocked、其他状态页报 rate_limited；读 __UNIVERSAL_DATA_FOR_REHYDRATION__ 的 webapp.video-detail；bitrateInfo 转 Format，imagePost 转 Images
  waf.go: 挑战页 cs 字段解码，求 sha256(a‖n)==c 的 n，写入 wci 指定名的放行 Cookie
