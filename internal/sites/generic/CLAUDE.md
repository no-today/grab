module: internal/sites/generic/
level: L2
parent: internal/sites/CLAUDE.md
members:
  generic.go: 兜底提取器；直链按 Content-Type 与扩展名成流；HTML 依次读 og:video、twitter:player:stream、video/audio/source、JSON-LD、裸媒体链接；读取 m3u8 清单，把分辨率、帧率、码率、编码写入格式（多档主清单展开为每档一条）；无媒体时把至多 3 个 iframe 交还注册表
