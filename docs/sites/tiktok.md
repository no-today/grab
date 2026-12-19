# TikTok 下载方案

> **一句话**：读视频页内嵌的 `__UNIVERSAL_DATA_FOR_REHYDRATION__` JSON 取视频地址。遇到 WAF 拦截时，先求解工作量证明拿到放行 Cookie，再重取一次。

代码：`internal/sites/tiktok/tiktok.go`（入口、取数、Item → Media）、`internal/sites/tiktok/waf.go`（WAF 工作量证明求解）。

## 1. 支持范围

`Match` 命中两类 URL（`tiktok.go`）：

- 短链：主机为 `vm.tiktok.com` 或 `vt.tiktok.com`（含子域），任意路径。
- 长链：主机为 `tiktok.com` 或其子域，且路径匹配 `/(video|photo)/<数字>`，如 `www.tiktok.com/@user/video/7xxx`、`www.tiktok.com/@user/photo/7xxx`。

内容类型：

- 视频：支持。
- 图文帖（item 带 `imagePost.images`）：支持，产出 `Images` 图集，配乐忽略。
- 直播（`/@user/live`）：不支持。路径无 `/video/<id>`，TikTok 解析器不命中，落入 generic 兜底。
- 用户主页、`m.tiktok.com/v/<id>.html` 等其他形态：不支持，落入 generic。
- 短链展开后不是作品页时，交还注册表重新路由，同上。

## 2. 下载方案总览

```mermaid
sequenceDiagram
    participant U as grab
    participant V as vm/vt.tiktok.com
    participant T as www.tiktok.com
    participant C as 视频 CDN

    opt 短链
        U->>V: GET 短链（桌面 UA），跟随重定向
        V-->>U: 最终 URL（www.tiktok.com/@user/video/<id>…）
        U->>U: env.Resolve(最终 URL) 重新路由
    end
    U->>T: GET /@/video/<id>（Accept: text/html…）
    alt 页面含 __UNIVERSAL_DATA_FOR_REHYDRATION__
        T-->>U: HTML + Set-Cookie（含 tt_chain_token，进共享罐）
    else WAF 挑战页
        T-->>U: 挑战页（id="cs" / id="wci"）
        U->>U: 求 n 使 sha256(a‖n)==c，生成放行 Cookie
        U->>T: 带放行 Cookie 重取 /@/video/<id>（又遇挑战则再解，最多 3 轮）
        T-->>U: HTML
    else 地区不可用
        T-->>U: 302 → /status?status=7
        U-->>U: geo_blocked
    end
    U->>U: __DEFAULT_SCOPE__["webapp.video-detail"].itemInfo.itemStruct
    U->>U: video.bitrateInfo[].PlayAddr.UrlList[-1] → Format
    U->>C: 下载：GET 流地址（Referer tiktok.com + 共享罐 Cookie）
    C-->>U: mp4（Range 分段）
```

不使用 PageRunner，不涉及签名参数。

## 3. 关键步骤

1. 短链展开（`tiktok.go`）
   - 端点：短链本身，GET，跟随重定向。请求头为 httpx 默认（桌面 Chrome UA、`Accept-Language: en-US`）。
   - 输出：最终 URL，交给 `env.Resolve`，递归深度受 `Registry.maxDepth=3` 限制。
2. 取视频页（`fetchPage`，`tiktok.go`）
   - 输入：路径中的数字 ID。端点固定为 `https://www.tiktok.com/@/video/<id>`，用户名留空；`/photo/` 链接同样改写为 `/video/`。
   - 请求头：桌面 UA，`Accept: text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8`。无 Referer。
   - 页面含数据标记即返回；否则尝试求解 WAF。
   - 最终 URL（跟随重定向后）为 `/status` 时直接报错：`status=7`（“This page is not available in your area”）为 `geo_blocked`，其他状态为 `rate_limited`。
3. WAF 求解（`solveWAF`，`waf.go`）
   - 输入：挑战页 HTML。读 `<p id="cs" class="…">`（无填充 base64 的 JSON）与 `<p id="wci" class="…">`（Cookie 名）。
   - 解出 `{"v":{"a":…,"c":…}}`，从 0 到 1 000 000 枚举十进制 n，直到 `sha256(a‖n) == c`。
   - 把 `base64(n)` 写入字段 `d`，整个 JSON 再 base64 作为 Cookie 值；Cookie 名取 `wci`。
   - 写入罐：`SetCookie("https://www.tiktok.com/", name, value)`，Domain 为 `www.tiktok.com`。随后重取页面；放行 Cookie 有时只管一次请求，重取又遇挑战时再解，最多 3 轮。服务端放行后同时下发 `_waftokenid`、`ttwid`、`msToken`。
   - 求解失败时不报错，原页面继续向下走，最终在数据标记检查处失败。
4. 读 rehydration 数据（`tiktok.go`）
   - 数据位置：`<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">` 后的 JSON。
   - 路径：`__DEFAULT_SCOPE__` → `webapp.video-detail`；`statusCode` 非 0 即失败；条目在 `itemInfo.itemStruct`。
5. Item → Media（`fromItem`，`tiktok.go`）
   - 元数据：`id`、`desc`、`author.uniqueId`、`createTime`、`video.cover`、`video.duration`（秒）。
   - `PageURL` 重建为 `https://www.tiktok.com/@<uniqueId>/video/<id>`，图文帖也用 `/video/`。
   - `Media.Headers = {Referer: https://www.tiktok.com/}`。

## 4. 格式与流

- `video.bitrateInfo[]` 每档一条：ID 为 `GearName`；URL 取 `PlayAddr.UrlList` 最后一个；`CodecType` 含 `265` 时 VCodec 为 `hvc1`，否则 `avc1`；ACodec `mp4a`；带宽高、`Bitrate`、`DataSize`。
- `bitrateInfo` 无可用地址时，退回 `video.playAddr` 生成单条 `play`。
- 全部为 `Kind=AV`、`Protocol=HTTPS`、`Ext=mp4`。无分离流，无 HLS/DASH。
- 水印：代码不做水印处理，不读 `downloadAddr`。推测 `bitrateInfo`/`playAddr` 为站内播放流，不带水印。
- 下载：选流规则见 [一条命令怎么跑](../flow.md)。解析与下载共用同一个 HTTP 客户端，页面下发的 `tt_chain_token` 等 Cookie 下载时自动带上；离开这个 Cookie，视频地址会 403。
- 图文帖：`Images` 取每张 `imageURL.urlList[0]` 与 `imageWidth/imageHeight`，`download.gallery` 逐张下载。
- ffmpeg：视频与图集下载都不需要。

## 5. 字幕

无。解析器不填 `Subtitles`。`grab text` 走语音识别：下载 AV 流 → ffmpeg 转 16 kHz WAV → whisper-cli，需要 ffmpeg 与 whisper.cpp。图文帖无音频流，`grab text` 返回 `unsupported`。

## 6. 鉴权与 Cookie

- 公开视频无需登录。
- 流 CDN 校验 Referer 与 `tt_chain_token` Cookie；该 Cookie 由视频页响应写入共享罐，不需要用户提供（依据 `tiktok.go` 注释）。
- WAF 放行 Cookie 由 grab 自行计算写入。
- `--cookies` / `--cookies-from-browser` 灌入的 Cookie 随全部请求发送，可用于需要登录或风控较严的场景；代码中没有依赖特定登录 Cookie 名的逻辑。

## 7. 失败模式

| Code（退出码） | 触发条件 | 用户该怎么做 |
|---|---|---|
| `geo_blocked`（7） | 被重定向到 `/status?status=7`（`tiktok.go`）；机房 IP 的代理也会被这样拦 | 用 `--proxy` 换到可用地区，最好是住宅 IP |
| `rate_limited`（6） | 页面（含 WAF 重取后）没有 rehydration 数据标记；或被重定向到其他状态页（`tiktok.go`） | 加 `--cookies-from-browser`，或换网络 / `--proxy` |
| `not_found`（4） | `webapp.video-detail.statusCode` 非 0，消息带 `statusMsg`（`tiktok.go`） | 检查视频是否删除、私密或地区受限 |
| `site_changed`（8） | 无 `itemInfo.itemStruct`；或无任何流且无图片（`tiktok.go`） | 解析器需要更新 |
| `network`（10） | 网络错误或 5xx 重试耗尽 | 检查网络或代理 |
| `failed`（1） | 页面或流返回 403 等未分类 4xx | 视情况换网络或加 Cookie |
| `not_found`（4） | 下载阶段 `Select` 无匹配流 | 用 `grab info --json` 查看可用 ID |


## 8. 外部依赖与脆弱点

- `__UNIVERSAL_DATA_FOR_REHYDRATION__` 及 `webapp.video-detail` 路径由 TikTok 前端决定。
- `bitrateInfo` 字段为大写驼峰（`PlayAddr`、`UrlList`、`GearName`），与 `playAddr` 小写风格并存，任一改名即丢流。
- WAF 挑战格式（`cs`/`wci` 元素、`v.a`/`v.c` 字段、上界 1 000 000）硬编码；挑战升级（如要求 JS 指纹）即失效。WAF 最多连续求解 3 轮。
- 页面 URL 用 `/@/video/<id>` 占位用户名；推测 TikTok 若停止接受空用户名会全部失败。
- 流地址有时效，且绑定 `tt_chain_token`；跨进程复用 `--json` 输出中的 URL 推测会 403。
