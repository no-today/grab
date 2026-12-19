module: internal/sites/youtube/
level: L2
parent: internal/sites/CLAUDE.md
members:
  youtube.go: 入口；带视频 ID 的地址走 player 流水线，其余转交 playlist.go；innertube 统一封装 /youtubei/v1 请求；sw.js_data 取 visitorData，登录 Cookie 生成 SAPISIDHASH；按客户端序列请求 /youtubei/v1/player，按 itag 去重合并；元数据跨应答取首个非空值，标题或发布日期仍缺时经 web 客户端 player 应答补全（取元数据不取流）；章节取自简介里的时刻目录；字幕取 captionTracks 的 vtt，kind=asr 标记为自动轨
  playlist.go: ?list=、@handle、/channel、/c、/user 经 browse 分页展开为 Entries，凑够 Env.Limit 即停；频道映射为上传列表 VLUU…，handle 经 navigation/resolve_url 取频道 ID；分页令牌兼容 continuationItemViewModel 与 continuationItemRenderer
  clients.go: Innertube 客户端身份表，signIn 标记接受登录授权头的客户端（visionOS 不接受，带上即 400）；匿名序列 visionOS（免 JS）→ tv_samsung（需 JS），登录序列 tv_downgraded → visionOS → tv_samsung；web 用于 browse 与补全元数据，不取流；对齐 yt-dlp 2026.12.12
  player.go: iframe_api 定位播放器版本，取 tv-player-ias.js 与 signatureTimestamp；n 与 sig 挑战一次批量交给 JS 运行时
  formats.go: streamingData 转 Format；signatureCipher 拆出 s/sp/url；多音轨 ID 追加语言，DRC 追加 -drc；缺解的流丢弃；streamPool 按 itag 合并各客户端的流，没有 JS 运行时则略过待解密的流
  ejs/: yt-dlp/ejs 0.9.0 求解器（Unlicense）
