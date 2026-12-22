module: internal/frame/
level: L2
parent: /CLAUDE.md
members:
  frame.go: Source 为抽帧来源；Local 打开本地文件（ProbeDuration 用 ffmpeg 探测时长，也供缺少时长的远程概览使用），Remote 经 pick 选流、HTTPS 流起 relay、HLS/DASH 清单直交 ffmpeg；Grab 每个时刻一次 ffmpeg（-ss 前置，精确到帧），至多 4 路并行，远程失败重试一次，成品名「来源_时刻_尺寸.jpg」已存在即复用；Sample 顺序解码一遍按固定间隔取帧（帧多、间隔短时用）；Stamp 格式化时刻；ffmpeg 路径取 download.FFmpegPath
  pick.go: pick 选长边不小于目标的最小视频流，直链优先于清单，H.264 优先，尺寸未知者靠后
  relay.go: 127.0.0.1 上的转发，把 ffmpeg 的 Range 请求经 httpx 以 4 MiB 分片向上游请求再连续写回，复用 Cookie 罐、代理与重试，绕开无界 Range 限速；上游不支持 Range 时原样转发；记下最近一次上游失败并留在错误链上，cli 见 403 即换新地址
  grid.go: Grid 把帧按列拼成一张 JPEG，格间距 CellGap，每格左下角以内置 5×7 点阵字体标出时刻
  scene.go: Source.Scenes 以每秒一帧 64×36 灰度图与锚点（上次切换时的画面）比平均差值检出画面切换，MinGap 内的再次变化把切换时刻后移到画面稳定处；结果按参数缓存为 JSON；ScanSize 为检测所用流的目标长边；Dense 判定切换过密（多为实拍）
