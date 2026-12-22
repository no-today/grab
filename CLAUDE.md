project: grab - 主流平台（YouTube / Bilibili / 抖音 / TikTok / X）与通用嗅探的媒体下载与转文字 CLI，面向人与 AI agent
stack: Go 1.27 + golang.org/x/sync（errgroup，download、frame、matroska、screen）+ golang.org/x/text v0.45.0（字幕文件的 GBK、Big5、韩日文解码，subtitle）+ spf13/cobra v1.10.2 与 spf13/pflag v1.0.9（命令树与 Tab 补全）+ ebitengine/purego v0.11.3（无 cgo 调用 macOS WebKit 与 Vision）+ 外部运行时 ffmpeg（合流、清单转存、取帧、转 WAV、探测本地文件）、bun/deno/node（YouTube 播放器挑战求解）、whisper.cpp（语音转文字）与 yt-dlp（可选，后备解析）
directory:
  cmd/grab/: 进程入口，主线程交给 webkit，装配站点并转交 CLI
  internal/media/: 领域模型 Media/Format 与分类错误 Code，全仓唯一数据契约
  internal/extractor/: Extractor 插件契约、Env 依赖包、PageRunner 浏览器扩展点、Registry 路由
  internal/sites/: 站点提取器（7 个子目录：all/、youtube/、bilibili/、douyin/、tiktok/、x/、generic/），一站一包，all/ 显式列出全部站点，彼此零依赖
  internal/httpx/: 唯一 HTTP 出口，共享 Cookie 罐、重试、请求日志
  internal/jsrt/: 外部 JS 运行时探测与执行
  internal/ytdlp/: 后备解析，调用本机 yt-dlp（可选），实现 extractor.Backup；自研解析失效、站点不在支持之列或流地址反复 403 时启用
  internal/webkit/: 浏览器层：macOS 系统 WebKit 中打开页面执行脚本，实现 PageRunner；Main 接管主线程
  internal/cocoa/: 经 purego 调用 Objective-C 框架的共用小工具，webkit 与 ocr 共用
  internal/ocr/: 屏幕文字识别边界，当前实现 macOS Vision
  internal/browsercookie/: 读取本机 Chromium 系浏览器的登录 Cookie（macOS，依赖系统 sqlite3 与 security）
  internal/scrape/: JSON 路径容错访问与轻量 HTML 读取
  internal/subtitle/: 字幕格式解析与渲染（vtt、srt、ass、bcc ↔ 带时间片段），识别字幕文件编码
  internal/matroska/: 凭 mkv 索引直接取内嵌字幕，不读完整个文件
  internal/asr/: 语音转写边界，当前实现 whisper.cpp（外部命令 whisper-cli）
  internal/transcript/: 视频转文字编排：字幕优先，无字幕时语音识别，结果缓存
  internal/download/: 格式选择、Range 分段并发取流、FFmpeg 合流；读取本地文件的流信息与字幕
  internal/frame/: 按时刻取静帧、带时刻标签的拼板与画面切换检测；本地文件或远程流（本地转发按需取片段）
  internal/screen/: 画面文字轨：选帧、识字、去重，略去口播已念的文字
  internal/cli/: 根命令下载，text 转文字，frame 看画面，info 查详情。管理补全、配置、终端输出和退出码
  internal/archtest/: GEB 同构与依赖分层硬门禁
  docs/: 新人文档，从 docs/README.md 读起；sites/ 各站点下载方案
  .github/workflows/: CI，macOS 与 Linux 上运行 make check
config:
  README.md、README.zh-CN.md: 对外首页，中英文内容一致；LICENSE 为 MIT
  go.mod: 模块 github.com/no-today/grab
  Makefile: build（bin/grab）/ install（go install 到 GOBIN，写入 zsh 补全 _grab，不改 shell 启动文件）/ setup（依赖 install，无配置时写入推荐配置，复制 AI skill）/ check 统一入口 / health 真实站点巡检
  skills/grab/SKILL.md: 给 AI agent 的用法与输出契约，make setup 复制到 ~/.claude、~/.codex、~/.agents 的 skills 目录；TestExitCodesDocumented 校验该文件和 docs/errors.md 的退出码表
  config.example: 推荐配置，make setup 的配置来源，TestExampleConfigParses 保证可解析
