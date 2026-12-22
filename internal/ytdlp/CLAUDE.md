module: internal/ytdlp/
level: L2
parent: /CLAUDE.md
members:
  ytdlp.go: Detect 按 GRAB_YTDLP、PATH 查找 yt-dlp，缺失返回 nil；Tool 实现 extractor.Backup，以单次 JSON 输出解析链接，列表只取条目；匿名运行，忽略用户的 yt-dlp 配置，不接收登录 Cookie；取 ERROR 行作失败原因
  convert.go: info JSON 转 Media；保留直链与 HLS 流，只有 DASH 时退回整份清单，丢弃 DRM 流；自动字幕只留原声语言；流所需的 Cookie 写入 Format.Headers
