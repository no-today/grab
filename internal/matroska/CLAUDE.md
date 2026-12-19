module: internal/matroska/
level: L2
parent: /CLAUDE.md
members:
  matroska.go: Subtitle 凭 mkv 索引（Cues）并发取出一条文字字幕轨，只读索引与字幕所在位置，不读音视频；支持 zlib 与去前缀压缩；索引缺失、没有精确位置或条数与文件统计不符时返回 ErrNoIndex，由 download 改用 ffmpeg
  ebml.go: EBML 元素的读取：变长整数、逐个子元素、按 ID 取内容，越界视为没有
