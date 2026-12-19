module: internal/sites/douyin/
level: L2
parent: internal/sites/CLAUDE.md
members:
  douyin.go: 入口；v.douyin.com 展开；先读 iesdouyin 分享页 window._ROUTER_DATA，分享页无作品数据（site_changed）时经 Env.Page 在 douyin.com 页面内 fetch 详情接口，filter_detail 即判定不存在，Env.Page 为空返回 needs_runtime；其余错误原样上报
  aweme.go: aweme 对象转 Media；uri 经 aweme/v1/play 取无水印视频，最高 1080p，宽高按此标注；bit_rate 档位按 gear_name 去重、playwm 改 play；图文帖转 Images 并忽略配乐
