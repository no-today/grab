module: internal/sites/bilibili/
level: L2
parent: internal/sites/CLAUDE.md
members:
  bilibili.go: 入口；短链 b23.tv 展开后交还注册表；BV/av 稿件多 P 未指定 p 时返回条目；番剧 ss 返回条目、ep 返回单集；字幕与分段章节（view_points）取自 /x/player/wbi/v2，字幕仅登录用户可得，失败不影响视频；无分段章节时读简介里的时刻目录
  api.go: API 网关；finger/spi 写入 buvid3/buvid4；nav 取 wbi_img 生成 mixin key；WBI 签名；业务码映射为 media.Code
  formats.go: playurl 的 DASH 视频（ID=画质-编码族）、音频（含杜比、Hi-Res）与单段 durl 转 Format；主地址是 PCDN 节点时改用备用地址里的官方镜像
