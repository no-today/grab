# 抖音 下载方案

> **一句话**：展开短链后，先读 iesdouyin 分享页内嵌的 `window._ROUTER_DATA`；分享页目前只渲染外壳、不带作品数据，于是由浏览器层在 macOS 系统 WebKit 里打开 douyin.com 作品页，借页面自己的风控 SDK 签名请求详情接口。非 macOS 报 `needs_runtime`。

代码：`internal/sites/douyin/douyin.go`（入口、取数）、`internal/sites/douyin/aweme.go`（aweme → Media）；浏览器层在 `internal/webkit/`。

## 1. 支持范围

`Match` 命中两类 URL（`douyin.go`）：

- 短链：主机为 `v.douyin.com` 或其子域，任意路径。
- 长链：主机为 `douyin.com`、`iesdouyin.com` 或其子域，且能取到 aweme ID：
  - 路径匹配 `/(video|note|slides|share/(video|note|slides))/<8 位以上数字>`，如 `www.douyin.com/video/7xxx`、`www.douyin.com/note/7xxx`、`www.iesdouyin.com/share/video/7xxx/`。
  - 或查询参数 `modal_id`、`vid` 非空，如 `www.douyin.com/user/xxx?modal_id=7xxx`、`www.douyin.com/jingxuan?modal_id=7xxx`。参数值不校验格式。

内容类型：

- 视频：支持。
- 图文帖（aweme 带 `images`）：支持，产出 `Images` 图集，配乐忽略（`aweme.go`）。
- 直播（`live.douyin.com/<房间号>`）：不支持。路径无 aweme ID，抖音解析器不命中，落入 generic 兜底；结果取决于页面静态 HTML，推测多为 `not_found`。
- 用户主页、合集、搜索页（无 `modal_id`）：不支持，同样落入 generic。
- 短链展开后不是作品页时，交还注册表重新路由，同上。

## 2. 下载方案总览

```mermaid
sequenceDiagram
    participant U as grab
    participant V as v.douyin.com
    participant S as www.iesdouyin.com
    participant P as PageRunner（webkit）
    participant D as www.douyin.com
    participant C as 视频 CDN

    opt 短链
        U->>V: GET 短链（移动 UA），跟随重定向
        V-->>U: 最终 URL（iesdouyin.com/share/video/<id>/…）
        U->>U: env.Resolve(最终 URL) 重新路由
    end
    U->>S: GET /share/video/<id>/（移动 UA）
    S-->>U: HTML，内嵌 window._ROUTER_DATA
    alt loaderData.*.videoInfoRes.item_list[0] 存在
        U->>U: aweme
    else 分享页无作品数据（目前的常态） 且 Env.Page 非空（macOS）
        U->>P: Run(douyin.com/video/<id>, pageScript)
        P->>D: 打开作品页（首次访问常先过 JS 挑战，写 Cookie 后整页刷新）
        P->>D: 页面内 fetch /aweme/v1/web/aweme/detail/（SDK 自动补 a_bogus 等签名，带页面 Cookie）
        D-->>P: aweme_detail 或 filter_detail
        P-->>U: {"ok":true,"item":aweme} / {"ok":false,"why":…}
    else Env.Page 为空（非 macOS）
        U-->>U: needs_runtime
    end
    U->>U: fromAweme：play_addr.uri → aweme/v1/play；bit_rate[].url_list[0]（playwm→play）
    U->>S: 下载：GET /aweme/v1/play/?video_id=<uri>&ratio=1080p&line=0（Referer douyin.com）
    S-->>C: 302 重定向到 CDN（推测）
    C-->>U: mp4（Range 分段）
```

## 3. 关键步骤

1. 短链展开（`douyin.go`）
   - 输入：`v.douyin.com/xxx`。端点：短链本身，GET，跟随重定向。
   - 请求头：`User-Agent` 覆盖为 iPhone Safari（`mobileUA`）。
   - 输出：最终 URL，交给 `env.Resolve`，递归深度受 `Registry.maxDepth=3` 限制。
2. 分享页 SSR（`fromShare`，`douyin.go`）
   - 端点：`https://www.iesdouyin.com/share/video/<id>/`。图文帖也走该路径。
   - 请求头：`mobileUA`，`Accept-Language: en-US`（httpx 默认）。无 Referer。Cookie 罐有值则自动带上。
   - 数据位置：`window._ROUTER_DATA` 之后的首个 JSON；遍历 `loaderData` 的每个值，取 `videoInfoRes.item_list[0]`。
   - 无签名参数。
   - 现状：页面仍有 `_ROUTER_DATA`，但 `loaderData` 只有 `itemId`、`abParams` 等外壳字段，没有 `videoInfoRes`。此时分不清作品是否存在，报 `site_changed` 交给浏览器层判定。
3. 页面上下文降级（`fromPage`，`douyin.go`）
   - 前提：`Env.Page` 非空，即运行在 macOS 上（`internal/webkit`）。
   - 浏览器层每次新建一个不落盘的 WKWebView（无 Cookie、无窗口、不进 Dock），UA 为 WebKit 默认 UA 加 Safari 版本号。
   - 打开 `https://www.douyin.com/video/<id>`，等加载完成（最多 20 秒），页面内执行 `fetch("/aweme/v1/web/aweme/detail/?aweme_id=<id>&device_platform=webapp&aid=6383&version_code=190500&version_name=19.5.0&platform=PC&cookie_enabled=true")`，`credentials: "include"`。
   - `a_bogus` 等签名由页面风控 SDK 劫持 fetch 补上，grab 不自行计算。
   - 响应带 `filter_detail` 即确定拒绝（如 `core_dep` 作品不存在、`author_invalid` 作者失效），立即返回；空响应或其他失败最多重试 12 次，间隔 300 ms。返回 `{ok, item, why}` JSON 字符串。
   - 首次访问时风控页会写 Cookie 后整页刷新，脚本随旧页面中断；浏览器层等新页面加载完后重新执行，最多 3 次。
   - 整个任务限时 45 秒。实测单条 3–6 秒。
4. aweme → Media（`fromAweme`，`aweme.go`）
   - 元数据：`aweme_id`、`desc`（标题）、`author.nickname`、`create_time`、`video.cover.url_list[0]`、`video.duration`（毫秒）。
   - `Media.Headers = {Referer: https://www.douyin.com/}`，作用于全部流与图片下载。

## 4. 格式与流

- `play`：`video.play_addr.uri` 拼入 `https://www.iesdouyin.com/aweme/v1/play/?video_id=<uri>&ratio=1080p&line=0`。Note 为 `no watermark`。宽高取 `video.width/height`，短边超过 1080 时等比缩到 1080（接口最高给 1080p），无码率。详情接口偶尔不返回 `bit_rate`，此时只有这一条流，`Media.PartialFormats` 置真，下载时警告、`grab info` 注明。uri 以 `.mp3` 结尾时跳过。
- `bit_rate[]` 每档一条：ID 为 `gear_name`（缺省 `br<i>`）；详情接口对同一档位常给出多条（不同 CDN 路径），按 ID 保留第一条；URL 取 `play_addr.url_list[0]` 并把首个 `playwm` 替换为 `play`（去水印）。`is_h265` 或 `is_bytevc1` 为 1 时 VCodec 为 `hvc1`，否则 `avc1`；ACodec `mp4a`；带宽高、码率、`data_size`。
- 全部 Format 为 `Kind=AV`、`Protocol=HTTPS`、`Ext=mp4`。无分离音视频流，无 HLS/DASH。
- 选择：选流规则见 [一条命令怎么跑](../flow.md)。同高度时有码率的 `bit_rate` 档位胜过 `play`。
- 下载：单条直链，UA 为 httpx 默认的桌面 Chrome，不是移动 UA。
- 图文帖：`Images` 取每张 `url_list[-1]`（最后一个地址）及宽高，`download.gallery` 逐张顺序下载为 `<stem>_01.<ext>`。
- ffmpeg：视频与图集下载都不需要。`--embed-subs` 等字幕操作无字幕可嵌。

## 5. 字幕

无。解析器不填 `Subtitles`。`grab text` 走语音识别：下载音频（无纯音频流时取 AV 流）→ ffmpeg 转 16 kHz WAV → whisper-cli，需要 ffmpeg 与 whisper.cpp。图文帖无音频流，`grab text` 返回 `unsupported`。

## 6. 鉴权与 Cookie

- 分享页与 play 接口不要求 Cookie。
- `--cookies <cookies.txt>` 或 `--cookies-from-browser chrome[:Profile]`（仅 macOS）灌入共享 Cookie 罐，提取与下载共用，会随请求发送；代码中没有依赖特定 Cookie 名的逻辑。
- 浏览器层路径依赖页面自身 Cookie（`credentials: "include"`），与 grab 的 Cookie 罐无关；`--cookies-from-browser` 不会带进 WebKit，因此无法取需要登录的作品。

## 7. 失败模式

| Code（退出码） | 触发条件 | 用户该怎么做 |
|---|---|---|
| `needs_runtime`（9） | 分享页无作品数据（`site_changed`）且 `Env.Page` 为空 | 浏览器层只在 macOS 上有，换 macOS 运行 |
| `not_found`（4） | 分享页 HTTP 404/410 | 确认作品仍公开 |
| `network`（10） | 分享页或短链网络错误、5xx 重试耗尽 | 检查网络或 `--proxy` |
| `not_found`（4） | 详情接口返回 `filter_detail`，或 12 次均未拿到 `aweme_detail`；消息带原因（`douyin.go`） | 检查作品是否删除或私密 |
| `network`（10） | 浏览器层 45 秒内没有结果 | 检查网络后重试 |
| `site_changed`（8） | 页面脚本抛异常或返回非 JSON；页面反复刷新；aweme 无任何流；图文帖无图片地址 | 解析器需要更新 |
| `failed`（1） | 403 等未分类 4xx | 检查链接是否有效 |
| `not_found`（4） | 下载阶段 `Select` 找不到 `--format` 指定的流 | 用 `grab info --json` 查看可用 ID |


## 8. 外部依赖与脆弱点

- 分享页 `window._ROUTER_DATA` 目前已不带作品数据，这一级实际不产出；保留它是因为只多一次 HTTP 请求。
- `aweme/v1/play` 去水印接口与 `ratio=1080p`、`line=0` 为硬编码；抖音下线或加签即失效。`ratio` 不代表实际分辨率：实测 4K 原片给 1080p。
- `playwm → play` 是字符串替换，依赖 CDN 路径约定。
- 移动 UA 字符串硬编码为 iOS 17。
- 浏览器层依赖抖音页面的风控 SDK 自动给 `fetch` 加签；SDK 不再劫持 `fetch` 或改用别的接口即失效。`detail` 接口参数（`aid=6383`、`version_code=190500`）硬编码。
- 页面被替换的识别依赖 WebKit 的异常原文 `Completion handler for function call is no longer reachable`（`internal/webkit`）。
- 推测：海外 IP 访问 iesdouyin 分享页可能被拦截，表现为 403（退出码 1）或无数据（转入浏览器层）。
