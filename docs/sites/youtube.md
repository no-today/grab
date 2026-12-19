# YouTube 下载方案

> **一句话**：用几种不同的「客户端身份」请求 YouTube 的播放接口，合并它们返回的流。有的身份给出的流地址被加了密，要借本机 bun/deno/node 执行 YouTube 自己的播放器 JS 解开。

## 先读这段：YouTube 难在哪

- **客户端身份**：YouTube 的播放接口（innertube）根据请求自称的客户端（网页、电视、Vision Pro 等）返回不同的流。grab 依次扮演几种身份，取它们的并集。身份表在 `clients.go`，YouTube 风控一变，通常只改这张表。
- **加密的流地址**：电视等身份返回的地址带两道谜题：`n` 参数（不解开会被限速）和 `sig` 签名（不解开直接 403）。解法藏在当天的播放器 JS 里，每隔一段时间就变。
- **怎么解**：grab 不自己逆向。它内嵌 yt-dlp 维护的求解脚本（`ejs/`），连同当天的播放器 JS 交给本机 JS 运行时执行，拿回答案填进地址。
- **匿名与登录**：
  - 匿名时先用 visionOS 身份，它的流不加密；再用电视身份补充。
  - 带登录 Cookie 时首选 `tv_downgraded`（电视身份，能看会员和年龄限制内容），它的流要解密。
  - 没有 JS 运行时，略过待解密的流，只用 visionOS 的；一条可用的都没有才报 `needs_runtime`。会员和年龄限制内容因此需要 JS 运行时。
- **术语**：itag 是 YouTube 给每种流规格的编号，用来去重；visitorData 是访客标识；SAPISIDHASH 是用登录 Cookie 算出的授权头；SABR 是 YouTube 新的流协议，grab 不支持。

代码：`internal/sites/youtube/`（`youtube.go`、`clients.go`、`player.go`、`formats.go`、`playlist.go`、`ejs/`）。

## 1. 支持范围

主机：`youtube.com`、`youtu.be`、`youtube-nocookie.com` 及其子域（`m.`、`music.` 等，经 `extractor.HostIs`）。

视频 ID 必须匹配 `^[A-Za-z0-9_-]{11}$`。`videoID` 按以下顺序识别：

| 形态 | 示例 |
|---|---|
| 短链 | `youtu.be/<id>` |
| 查询参数 `v` | `/watch?v=<id>`（带 `&list=` 时仍按单视频处理） |
| 路径首段 | `/shorts/<id>`、`/embed/<id>`、`/live/<id>`、`/v/<id>`、`/e/<id>` |

无视频 ID 时，`isListURL` 识别列表与频道：`?list=<id>`、`/@handle[/...]`、`/channel/<id>`、`/c/<名>`、`/user/<名>`。两者都不命中时 `Match` 返回假，地址落到通用嗅探。

| 内容类型 | 状态 |
|---|---|
| 普通视频、Shorts、嵌入视频 | 支持 |
| 直播 | 部分支持：附带 `hlsManifestUrl` 作为 `hls` 格式；无专门处理 |
| 播放列表 | 支持，展开为 Entries |
| 频道（任意分页签） | 支持，一律映射为上传列表 `UU…` |
| 会员、年龄限制视频 | 需要登录 Cookie |
| 私人列表、稍后观看、合辑 `RD…` | 未专门处理；browse 不带授权头，推测失败 |
| DRM 流 | 不支持，带 `drmFamilies` 的流被丢弃 |
| SABR 专属流 | 不支持，无 `url` 也无 `signatureCipher` 的流被丢弃 |
| 章节 | 支持，取自简介里的时刻目录 |
| 字幕翻译轨、弹幕、评论 | 不支持 |

## 2. 下载方案总览

```mermaid
sequenceDiagram
    participant G as grab (youtube.Extract)
    participant SW as www.youtube.com/sw.js_data
    participant IF as www.youtube.com/iframe_api
    participant PJ as /s/player/{ver}/tv-player-ias.js
    participant IT as /youtubei/v1/player
    participant JS as JS 运行时 (bun/deno/node)
    G->>SW: GET
    SW-->>G: )]}' + JSON → visitorData (路径 [0][2][0][0][13])
    Note over G: Cookie 罐有 SAPISID / __Secure-3PAPISID 时<br/>生成 SAPISIDHASH，选登录序列
    loop 客户端序列：匿名 visionOS → tv_samsung；登录 tv_downgraded → visionOS → tv_samsung
        alt 客户端 needsJS 且播放器未加载
            G->>IF: GET
            IF-->>G: player\/{8位十六进制}\/
            G->>PJ: GET
            PJ-->>G: 播放器 JS；正则取 signatureTimestamp
        end
        G->>IT: POST {videoId, context.client, playbackContext.signatureTimestamp}
        IT-->>G: playabilityStatus + streamingData + videoDetails + captions
        Note over G: 校验 playability；按 itag 去重合并流；<br/>非 needsJS 客户端的流清空 n/sig
    end
    Note over G: 汇总全部 n 挑战与 s 签名（去重）
    G->>JS: stdin：ejs lib + core + {player, requests:[n, sig]}
    JS-->>G: stdout 末行 JSON {responses:[{data:挑战→答案}]}
    Note over G: 写回 n 与 sp 指定参数；缺解的流丢弃<br/>追加 hls 格式 → media.Media
```

ejs 是内嵌的 yt-dlp/ejs 0.9.0：`lib.min.js` 提供 meriyah 解析器与 astring 生成器，`core.min.js` 在播放器 AST 中定位 n 与 sig 变换函数并执行。Go 侧只拼装脚本，不内嵌 JS 引擎。

## 3. 关键步骤

1. **访客身份** `visitorData`
   - 请求：`GET https://www.youtube.com/sw.js_data`，默认桌面 UA。
   - 输出：剥离 `)]}'` 前缀后取 JSON 路径 `[0][2][0][0][13]`。失败时返回空串，不报错。
2. **登录授权** `authHeader`
   - 输入：Cookie 罐中 `SAPISID`（缺失时用 `__Secure-3PAPISID`）、`__Secure-1PAPISID`、`__Secure-3PAPISID`。
   - 输出：`SAPISIDHASH <ts>_<sha1(ts + " " + secret + " " + origin)>`，附带 `SAPISID1PHASH`、`SAPISID3PHASH`。无 SAPISID 类 Cookie 时为空，走匿名序列。
3. **播放器加载** `loadPlayer`（仅 needsJS 客户端触发，成功后复用）
   - `GET https://www.youtube.com/iframe_api`，正则 `player\\?/([0-9a-fA-F]{8})\\?/` 取版本。
   - `GET https://www.youtube.com/s/player/<ver>/tv-player-ias.vflset/tv-player-ias.js`。
   - 正则 `(?:signatureTimestamp|sts)\s*:\s*([0-9]{5,8})` 取 sts。加载失败时跳过该客户端。
4. **player 请求** `callPlayer` → `innertube`
   - `POST https://www.youtube.com/youtubei/v1/player?prettyPrint=false`。
   - 请求体：`videoId`、`contentCheckOk`、`racyCheckOk`；`context.client` 含 `clientName`、`clientVersion`、`userAgent`、`hl=en`、`gl=US`、设备字段、`visitorData`；needsJS 客户端且 sts>0 时加 `playbackContext.contentPlaybackContext{html5Preference, signatureTimestamp}`。
   - 请求头：`User-Agent`（客户端 UA）、`Origin`/`X-Origin`、`X-YouTube-Client-Name`、`X-YouTube-Client-Version`、`X-Goog-Visitor-Id`；登录时加 `Authorization` 与 `X-Goog-AuthUser: 0`，visionOS 除外（它不接受授权头）。Cookie 由 httpx 共享罐自动附带。
   - 客户端身份（`clients.go`）：

     | key | Client-Name | clientName | needsJS | 用途 |
     |---|---|---|---|---|
     | visionos | 101 | VISIONOS | 否 | 匿名首选，免解密 |
     | tv_samsung | 7 | TVHTML5 | 是 | 匿名、登录兜底 |
     | tv_downgraded | 7 | TVHTML5 | 是 | 登录首选，承接会员与年龄限制 |
     | web | 1 | WEB | 是 | 列表展开（browse），补全元数据；不取流 |

5. **流解析** `parseStreams`：遍历 `formats` 与 `adaptiveFormats`。有 `url` 直接用；否则拆 `signatureCipher` 得 `url`、`s`（签名）、`sp`（写回参数名，缺省 `signature`）。`n` 取自 URL 查询参数。itag 去重，先到的客户端优先；`env.JS` 为空时待解密的流不参与去重，直接略过。
6. **批量求解** `decode` → `player.solve`：去重后的 n 与 sig 挑战一次交给 `env.JS.Run`。输出取 stdout 最后一行以 `{` 开头的 JSON。
7. **写回** `applySolutions`：签名写入 `sp` 参数，n 替换原值。sig 无解则丢弃该流；n 无解且已获得 n 结果时丢弃该流。
8. **组装 Media** `buildMedia`：标题、作者、简介、时长、发布日期跨多个应答取首个非空值；`Live` 只看第一个应答；标题或发布日期仍缺时，`fillMeta` 以 web 身份再请求一次 player 补全；章节由 `extractor.DescriptionChapters` 从简介读出；缩略图固定为 `i.ytimg.com/vi/<id>/maxresdefault.jpg`。
9. **列表展开** `playlist.go`
   - `?list=X` → browseId `VLX`；`/channel/UC…` → `VLUU…`；`@handle`、`/c/`、`/user/` 先 `POST /youtubei/v1/navigation/resolve_url` 取 `UC…` 再转 `VLUU…`。
   - `POST /youtubei/v1/browse`（web 身份，无 visitorData、无授权头），收集 `lockupViewModel` 中 `contentType=LOCKUP_CONTENT_TYPE_VIDEO` 的视频。
   - 分页令牌取自 `continuationItemViewModel` 或 `continuationItemRenderer` 内的 `token`，最多 500 页；带 `--limit N` 时凑够 N 条即停。产出只含 Entries 的 Media。

## 4. 格式与流

| Format | ID | Kind | Protocol | 来源 |
|---|---|---|---|---|
| 合流 | itag | AV | HTTPS | `formats`（mimeType 含两个 codec） |
| 仅视频 | itag | Video | HTTPS | `adaptiveFormats` |
| 仅音频 | itag，多音轨追加 `-<lang>`，DRC 追加 `-drc` | Audio | HTTPS | `adaptiveFormats` |
| HLS | `hls` | AV | HLS | 首个非空 `hlsManifestUrl` |

- 不产出 DASH 格式。
- 扩展名取 mime 子类型；`audio/mp4` 记为 `m4a`。`Note` 含画质或音轨名与客户端 key。
- 每个 HTTPS Format 带 `Headers{User-Agent: 取得它的客户端 UA}`；HLS 格式不带请求头。
- 选流规则见 [一条命令怎么跑](../flow.md)。
- 选中分离的视频与音频时需要 ffmpeg 无损合流为 MP4（`-c copy`）。HLS 交 ffmpeg remux。单条 HTTPS 流走 Range 分段并发与断点续传，不需要 ffmpeg。

## 5. 字幕

- 来源：首个含 `captions.playerCaptionsTracklistRenderer.captionTracks` 的应答（TV 客户端与 visionOS 缺字幕时由其他应答补）。
- 每条轨 URL 为 `baseUrl + "&fmt=vtt"`，`Ext` 固定 `vtt`；`kind=asr` 标记为 `Auto`；`Name` 取 `name.simpleText` 或 `name.runs[0].text`。
- 下载由 `download.FetchSubtitle` 发起，只带 Media 级请求头（YouTube 为空）与共享 Cookie。`grab text` 字幕优先，无字幕时转 whisper.cpp。

## 6. 鉴权与 Cookie

- 匿名可取大多数公开视频。会员、年龄限制、「确认你不是机器人」风控需要登录态。
- 登录态来源：`--cookies <cookies.txt>`（Netscape 格式）或 `--cookies-from-browser chrome[:配置名]`（仅 macOS；支持 chrome、edge、brave、arc、chromium，经钥匙串解密）。
- 两者都灌入同一个 httpx Cookie 罐。`authHeader` 从罐中读取 `SAPISID` 类 Cookie，存在即切换到登录客户端序列并附加 SAPISIDHASH。
- 列表 browse 不带授权头，只依赖 Cookie 罐自动附带的 Cookie。

## 7. 失败模式

| Code（退出码） | 触发条件 | 用户该做什么 |
|---|---|---|
| `not_found`（4） | playability `ERROR`；`UNPLAYABLE` 且原因不含 country；其他未知状态；列表 browse 返回 400 或 alert；频道无法解析为 `UC…`；`resolve_url` 失败；列表无公开视频 | 核对链接；私密内容换登录 Cookie |
| `login_required`（5） | `LOGIN_REQUIRED` 且原因不含 "not a bot"（如年龄确认、会员） | 传 `--cookies` 或 `--cookies-from-browser` |
| `rate_limited`（6） | `LOGIN_REQUIRED` 且原因含 "not a bot" | 用登录 Cookie；换网络或代理 |
| `geo_blocked`（7） | `UNPLAYABLE` 且原因含 country | `--proxy` 换地区 |
| `site_changed`（8） | 应答 OK 但无 `streamingData`；全部流被过滤；iframe_api 无播放器版本；求解器执行失败、无 JSON、返回 error | 升级 grab（更新 clients.go 或 ejs） |
| `needs_runtime`（9） | 未探测到 bun/deno/node，且没有免解密的流；需合流或 HLS 但缺 ffmpeg | 安装运行时，或设 `GRAB_JS_RUNTIME` / `GRAB_FFMPEG` |
| `network`（10） | 网络层失败重试耗尽；browse 分页失败 | 检查网络与代理 |

- 多客户端都失败时，`pickProblem` 按 not_found > login_required > geo_blocked > rate_limited > needs_runtime 取第一个；否则合并全部错误。
- innertube 的 HTTP 4xx 按通用规则分类，见 [错误与退出码](../errors.md)。

## 8. 外部依赖与脆弱点

外部依赖：

- JS 运行时：bun > deno > node（`jsrt.Detect`，`GRAB_JS_RUNTIME` 覆盖）。visionOS 给出免解密流时可不需要。
- ffmpeg：分离流合流与 HLS 转存。
- macOS `security` 与 `/usr/bin/sqlite3`：仅 `--cookies-from-browser` 使用。

脆弱点（从高到低，排序为推测）：

1. 客户端身份表 `clients.go`：版本号、UA、设备字段对齐 yt-dlp 2026.12.12。YouTube 收紧某客户端（要求 PO token、只给 SABR）时该客户端失效。
2. ejs 求解器：播放器 JS 结构变化时 `core.min.js` 无法定位 n/sig 函数，需替换两个 JS 文件。
3. 正则：`playerIDRe`（iframe_api 中的播放器版本）与 `stsRe`（signatureTimestamp）。
4. `visitorData` 的固定数组路径 `[0][2][0][0][13]`；失效时静默为空，推测会提高风控概率。
5. browse 渲染结构：依赖 `lockupViewModel`、`contentId`、`contentType` 与两种 continuation 节点名。
6. playability `reason` 文案匹配（"not a bot"、"country"）：文案变化导致分类退化为 not_found。
