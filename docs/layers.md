# 代码分层

## 规则只有一条：上层依赖下层

```mermaid
flowchart TB
  entry["cmd/grab · 入口"]
  cli["cli · 命令行"]

  subgraph parse["解析：链接 → Media"]
    direction LR
    sites["sites/*<br/>各站点解析器"] -- 由 sites/all 列入 --> extractor["extractor<br/>接口 · 注册表"]
  end

  subgraph produce["产出：Media → 文件 / 文字"]
    direction LR
    transcript["transcript"] --> download["download"]
    transcript --> asr["asr"]
    frame["frame"] --> download
    screen["screen"] --> frame
    screen --> ocr["ocr"]
  end

  subgraph infra["基础工具"]
    direction LR
    httpx ~~~ jsrt ~~~ ytdlp ~~~ scrape ~~~ subtitle ~~~ matroska ~~~ browsercookie ~~~ webkit ~~~ cocoa
  end

  media[("media · 数据结构与错误")]

  entry --> cli
  cli --> parse
  cli --> produce
  parse --> infra
  produce --> infra
  parse -- 产出 Media --> media
  produce -- 消费 Media --> media
```

三点要记住：

- **解析和产出互不认识**。站点不知道下载怎么做，下载不知道数据来自哪个站点，两边只通过 `media` 交接。
- **站点之间互不依赖**。改 YouTube 不会影响 B 站。
- **所有 HTTP 请求都走 `httpx`**。下载和解析共用同一个客户端，所以站点拿到的 Cookie 下载时自动带上。

这些规则由测试保证：`internal/archtest` 的 `TestLayers` 在 `go test ./...` 时检查，违反即失败。

## 精确依赖

图只画层与层的方向。每个包允许依赖哪些包，以 `internal/archtest/arch_test.go` 的 `layers` 表为准：

| 包 | 允许依赖 |
|---|---|
| `cmd/grab` | `cli`、`sites/all`（取注册表）、`webkit`（交出主线程） |
| `cli` | `extractor`、`download`、`transcript`、`frame`、`screen`、`browsercookie`、`subtitle`、`httpx`、`jsrt`、`webkit`、`ytdlp`、`media` |
| `sites/*` | `extractor`、`httpx`、`jsrt`、`scrape`、`media` |
| `extractor` | `httpx`、`jsrt`、`media` |
| `transcript` | `download`、`asr`、`subtitle`、`media` |
| `frame` | `download`（取 ffmpeg 路径）、`httpx`、`media` |
| `download` | `httpx`、`subtitle`、`matroska`、`media` |
| `asr` | `subtitle`、`media` |
| `screen` | `frame`、`ocr`、`subtitle`、`media` |
| `ocr` | `cocoa`、`media` |
| `webkit` | `cocoa`、`media` |
| `httpx`、`subtitle`、`ytdlp` | `media` |
| `media`、`scrape`、`jsrt`、`browsercookie`、`cocoa`、`matroska` | 无 |

第三方库也有白名单：`golang.org/x/sync` 只在 `download`、`frame`、`matroska`、`screen`，`golang.org/x/text` 只在 `subtitle`，`spf13/cobra` 与 `spf13/pflag` 只在 `cli`，`ebitengine/purego` 只在 `webkit`、`cocoa`、`ocr`。

## 外部程序

grab 不内嵌 JS 引擎、浏览器或识别模型，这些都调用本机程序或系统框架：

| 程序 | 谁调用 | 用来做什么 | 缺失时 |
|---|---|---|---|
| ffmpeg | `download`、`frame` | 合并音视频、转存 HLS/DASH、封装字幕、转 WAV、探测本地文件、取没有索引的内嵌字幕、按时刻取帧 | 需要它的下载、`grab frame` 和读取本地文件时报 `needs_runtime` |
| bun / deno / node | `jsrt` | YouTube 播放器解密 | 略过需要解密的 YouTube 流，没有其他流时报 `needs_runtime` |
| yt-dlp（可选） | `ytdlp` | 自研解析失败时代为解析，不负责下载 | 没有后备，直接报原来的错误 |
| whisper-cli | `asr` | 语音识别 | 无字幕视频的 `grab text` 报 `needs_runtime` |
| 系统 WebKit（macOS） | `webkit` | 在真实页面里执行脚本（抖音取数） | 非 macOS 上抖音报 `needs_runtime` |
| 系统 Vision（macOS） | `ocr` | 识别画面上的文字 | 非 macOS 上 `grab text --screen` 报 `needs_runtime` |
| sqlite3、security | `browsercookie` | 读 Chromium 系浏览器的 Cookie 库和钥匙串 | `--cookies-from-browser` 失败 |
