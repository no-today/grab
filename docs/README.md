# grab 文档

安装、隐私和使用边界见[项目首页](../README.zh-CN.md)。

把引号里的「链接」换成视频地址，保留引号。

```sh
grab "链接"          # 下载视频
grab text "链接"     # 转成文字
grab frame "链接"    # 看一张画面概览图
grab info "链接"     # 看标题、时长、字幕和清晰度
```

支持 YouTube、B 站、抖音、TikTok 和 X，也会尝试提取其他网页里的视频。装了 yt-dlp 时，这些都不行的链接交给它解析。

直接运行 `grab` 可以随时看到这四种用法。更多例子见[使用手册](usage.md)。

## 一张图看懂

```mermaid
flowchart LR
  url["视频链接"] --> parse["① 解析<br/>认出站点，找出可下载的流"]
  parse --> m[("Media<br/>标题 · 流地址 · 字幕")]
  m --> dl["② 下载<br/>取流，合并音视频"]
  m --> tx["② 转文字<br/>有字幕读字幕，没有就语音识别"]
  m --> frame["② 截图或生成概览图"]
  m --> info["② 显示详情"]
  dl --> file["视频文件"]
  tx --> text["文字稿"]
  frame --> image["图片"]
  info --> detail["详情"]
```

处理链接分两步。

1. **解析**：每个站点一个解析器，把链接变成 `Media`。
2. **输出结果**。下载、转文字、截图和详情复用同一份 `Media`。`text`、`frame` 和 `info` 也可以直接读取本地文件。

两步之间交接的是 `Media` 这个数据结构，外加一个共享的 HTTP 客户端：解析时站点写入的 Cookie，下载时自动带上（有的站点的视频地址离开这些 Cookie 就会 403）。除此之外两边互不认识，新增站点不用动下载代码，改下载也不用动站点代码。

## 阅读顺序

| 顺序 | 文档 | 读完能回答 |
|---|---|---|
| 1 | [核心概念](concepts.md) | Media、解析器、注册表分别是什么 |
| 2 | [一条命令怎么跑](flow.md) | 下载、转文字、截图和查详情各走哪些步骤 |
| 3 | [代码分层](layers.md) | 每个目录管什么，谁可以依赖谁 |
| 4 | [错误与退出码](errors.md) | 失败时为什么是这个退出码 |
| 5 | [新增一个站点](add-a-site.md) | 加站点要改哪几个文件 |
| 6 | [运行环境](runtime.md) | 配置文件、Cookie、环境变量、外部程序 |
| 7 | [各站点方案](sites/) | 某个站点具体怎么拿到视频地址 |
| 8 | [Agent 看视频](agent-watch.md) | AI agent 怎样用最少的时间和 token 理解一条视频 |
| — | [术语表](glossary.md) | 文档里出现的行话 |

## 代码地图

| 目录 | 一句话 |
|---|---|
| `cmd/grab/` | 程序入口，只做装配 |
| `internal/cli/` | 命令行：子命令、参数、输出格式、退出码 |
| `internal/sites/` | 每个站点一个子目录，各自的解析器 |
| `internal/extractor/` | 解析器的接口定义和注册表 |
| `internal/download/` | 选格式、分段下载、调用 ffmpeg 合并 |
| `internal/transcript/` | 转文字：字幕优先，没有就语音识别 |
| `internal/asr/` | 语音识别，调用本机 whisper-cli |
| `internal/subtitle/` | 字幕格式解析（vtt、srt、ass、B 站 bcc），识别字幕文件编码 |
| `internal/matroska/` | 凭 mkv 索引直接取内嵌字幕，不读完整个文件 |
| `internal/media/` | `Media` 数据结构和错误分类，全仓共用 |
| `internal/httpx/` | 唯一的 HTTP 客户端 |
| `internal/jsrt/` | 调用本机 bun / deno / node 执行 JS |
| `internal/ytdlp/` | 后备解析：调用本机 yt-dlp |
| `internal/scrape/` | 从 JSON 和 HTML 里容错取值的小工具 |
| `internal/webkit/` | 浏览器层：在 macOS 系统 WebKit 的页面里执行脚本 |
| `internal/frame/` | 按时刻取画面、拼缩略图、检测画面切换 |
| `internal/screen/`、`internal/ocr/` | 读出画面上的文字（macOS Vision） |
| `internal/cocoa/` | 调用 macOS 框架的共用小工具 |
| `internal/browsercookie/` | 读本机 Chromium 系浏览器的登录 Cookie（macOS） |
| `internal/archtest/` | 架构门禁测试：依赖方向、文档完整性 |
