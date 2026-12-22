# 通用嗅探 下载方案

> **一句话**：其他站点都不认领时兜底。媒体直链直接下载；网页则从 meta、video 标签、JSON-LD、裸链接里找媒体地址，遇到嵌入的播放器就交回注册表。

代码：`internal/sites/generic/generic.go`。依赖 `internal/scrape`（meta、标签、属性、JSON 解码）与 `extractor.Env.Resolve`（嵌入页回注册表）。

## 1. 支持范围

- `Match` 恒为 `true`（`generic.go`），接受任何 http/https URL。缺省协议的输入由 `extractor.ParseURL` 补 `https://`。
- 两类输入：
  - 媒体直链：最终 URL 的扩展名或响应 `Content-Type` 表明是媒体（见第 4 节）。
  - HTML 页面：`Content-Type` 含 `html` 或为空时，读取前 8 MiB 静态 HTML 嗅探。
- 不支持：
  - 由 JavaScript 动态加载（装了 yt-dlp 时由它接手）、`blob:` / `data:` 地址的媒体（`scrape.Resolve` 丢弃这两类）。generic 只读静态 HTML，不使用浏览器层。
  - 其他 `Content-Type`（如 `application/json`、`text/plain`、`application/octet-stream` 且扩展名不识别）：返回 `unsupported`。
  - 图集、播放列表：不产出 `Images` 与 `Entries`。
  - 直播：只要页面或直链暴露 `.m3u8`，按普通 HLS 交给 ffmpeg 转存；没有直播专门逻辑。

## 2. 嗅探策略

### 如何被选中

- `sites/all` 把 `generic.Extractor` 作为兜底交给注册表。
- `Registry.Find` 按 `sites/all` 清单顺序遍历站点解析器，全部不命中时返回兜底。
- 站点解析器的短链展开或 generic 的嵌入解析都经 `env.Resolve` 回到 `Registry.Extract`，递归深度上限 3，超限返回 `unsupported`。

```mermaid
sequenceDiagram
    participant R as Registry
    participant G as generic
    participant H as 目标站
    participant S as 其他站点解析器

    R->>R: Find(u)：无站点命中 → 兜底 generic
    R->>G: Extract(u)
    G->>H: GET u（Accept: */*，桌面 UA，跟随重定向）
    alt 最终 URL/Content-Type 是媒体
        H-->>G: 媒体响应（不读正文）
        G-->>R: 单条 Format 的 Media
    else HTML
        H-->>G: HTML（≤ 8 MiB）
        G->>G: ① og:video* / twitter:player:stream
        G->>G: ② <video>/<audio>/<source> 的 src、data-src
        G->>G: ③ JSON-LD 中任意层的 contentUrl、embedUrl
        G->>G: ④ 正文裸链接 *.m3u8/mpd/mp4/m4v/webm/mov/m4a/mp3/ogg
        alt 任一候选是媒体地址
            G-->>R: 全部媒体候选成 Format
        else 无媒体
            G->>G: ⑤ 收集 <iframe src>，与前四步的非媒体候选合并去重
            loop 前 3 个嵌入地址
                G->>R: env.Resolve(嵌入地址)
                R->>S: 路由到对应站点
                S-->>G: Media（Site ≠ Generic 才接受）
            end
            G-->>R: 首个成功的嵌入结果，或 not_found
        end
    end
```

### 线索与优先级

1. meta：依次 `og:video:secure_url`、`og:video:url`、`og:video`、`twitter:player:stream`，每个键取首个 `content`（匹配 `property` 或 `name`，大小写不敏感）。
2. 标签：所有 `<video>`、`<audio>`、`<source>` 开始标签的 `src`，缺省用 `data-src`。
3. JSON-LD：`<script type="application/ld+json">` 解码后递归遍历全部对象，收集 `contentUrl` 与 `embedUrl`；不检查 `@type`。
4. 裸链接：正则 `https?:(\\?/){2}…\.(m3u8|mpd|mp4|m4v|webm|mov|m4a|mp3|ogg)(\?…)?`，覆盖内联 JS/JSON 中 `\/` 转义的地址。
5. iframe：仅当前四步没有产出任何 Format 时才读。

每个候选先把 `\/` 还原为 `/`、按页面最终 URL 解析相对地址，再用 `classify` 判定：是媒体则 `addFormat`（同 URL 去重），否则进入嵌入候选。优先级只影响 Format 顺序，不淘汰后续候选。

## 3. 关键步骤

1. 首请求（`generic.go`）：`httpx.Send` GET 原 URL，请求头 `Accept: */*`、桌面 Chrome UA、`Accept-Language: en-US`。以 `resp.Request.URL`（重定向后）为基准。
2. 直链判定：`classify(final.Path, Content-Type)` 命中即用 `direct` 构造 Media：ID 与标题为文件名去扩展名，HTTPS 直链带 `Content-Length` 作为 Size。直链 Media 不设 `Headers`。
3. 页面元数据（`fromPage`）：标题取 `og:title`，缺省 `<title>`；缩略图 `og:image`；ID 为路径最后一段，为空时用主机名。`Media.Headers = {Referer: <页面最终 URL>}`。
4. 嵌入解析：对去重后的前 3 个嵌入地址调用 `env.Resolve`，忽略其错误；结果 `Site` 为 `Generic` 的也丢弃，避免把另一个无媒体页面当结果。

## 4. 格式与流

`classify`（`generic.go`）按顺序判定：

| 条件 | Protocol | Kind |
|---|---|---|
| 扩展名 `.m3u8` 或 Content-Type 含 `mpegurl` | HLS | AV |
| 扩展名 `.mpd` 或 Content-Type 含 `dash+xml` | DASH | AV |
| Content-Type `video/*` 或扩展名 mp4/m4v/webm/mov/mkv/flv | HTTPS | AV |
| Content-Type `audio/*` 或扩展名 mp3/m4a/ogg/oga/opus/flac/wav | HTTPS | Audio |

- Format ID 为 `<protocol>-<序号>`，如 `https-0`、`hls-1`。HTTPS 的 Ext 取 URL 扩展名，HLS/DASH 一律 `mp4`。
- 无宽高、码率、编码信息。`download.Select` 在高度都为 0 时优先 HTTPS 直链，其次按发现顺序取第一条。
- HTTPS：按通用下载流程处理，见 [一条命令怎么跑](../flow.md)。
- HLS/DASH：交给 ffmpeg `-i <清单> -c copy` 无损转存为 mp4，不续传；请求头只经 `-headers` 传 Referer，不传 UA 与 Cookie。推测 ffmpeg 对主清单按其默认规则选一路视频与一路音频。
- 需要 ffmpeg：HLS/DASH 必需；纯 HTTPS 直链不需要。
- 水印：不涉及。

## 5. 字幕

无。不填 `Subtitles`，不读 `<track>`。`grab text` 走语音识别（下载音频或 AV 流 → ffmpeg 转 WAV → whisper-cli）。嵌入解析命中其他站点时，字幕由该站点解析器决定。

## 6. 鉴权与 Cookie

- 无站点专属鉴权。`--cookies` / `--cookies-from-browser` 的 Cookie 进共享罐，随页面与 HTTPS 直链请求发送。
- HLS/DASH 转存由 ffmpeg 发请求，拿不到 Cookie 罐；需要 Cookie 的清单会失败。

## 7. 失败模式

| Code（退出码） | 触发条件 | 用户该怎么做 |
|---|---|---|
| `unsupported`（3） | 输入不是 http/https 地址；响应既非 HTML 也非媒体（`generic.go`）；嵌入递归超过 3 层 | 换作品页或直链 |
| `not_found`（4） | 静态 HTML 无媒体候选，且前 3 个嵌入均未被其他站点解析（`generic.go`） | 页面多半用 JS 加载媒体；从浏览器开发者工具取 m3u8/mp4 直链再交给 grab |
| `needs_runtime`（9） | HLS/DASH 下载时找不到 ffmpeg | 安装 ffmpeg 或设 `GRAB_FFMPEG` |
| `network`（10） | 网络错误或 5xx 重试耗尽 | 检查网络或 `--proxy` |
| `failed`（1） | 页面返回 403 等未分类 4xx；ffmpeg 转存失败 | 加 Cookie 或换来源 |

## 8. 外部依赖与脆弱点

- HTML 用正则读取，不构建 DOM；属性值含 `>` 或标签跨注释时可能漏读或误读。
- 只读静态 HTML 前 8 MiB；SPA、MSE（`blob:`）播放器无法嗅探。
- 裸链接正则会捕获页面里的广告、预告或无关媒体；全部成为 Format，默认选择可能不是正片。
- JSON-LD 不看 `@type`，任意对象的 `contentUrl` 都会被收集（可能是图片页面地址，进入嵌入候选）。
- 直链判定发出完整 GET，未读正文即关闭，对大文件会建立一次多余连接。
- ffmpeg 转存只带 Referer，依赖 UA 或 Cookie 的清单失败。
