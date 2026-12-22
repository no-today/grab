# X 下载方案

> **一句话**：以网页访客身份调用 X 网页端自己用的 GraphQL 接口，免登录拿到推文 JSON。视频是音画合一的 MP4 直链，直接下载，不需要 ffmpeg。

代码：`internal/sites/x/`（`x.go` 入口与解析，`api.go` 接口请求）。

## 1. 支持范围

主机：`x.com`、`twitter.com` 及其子域（如 `mobile.twitter.com`）。路径：

| 形态 | 示例 |
|---|---|
| 用户推文 | `x.com/<用户>/status/<ID>` |
| 无用户名 | `x.com/i/status/<ID>`、`twitter.com/i/web/status/<ID>` |
| 指定第 N 个媒体 | `x.com/<用户>/status/<ID>/video/2`、`.../photo/1`（N 为 1–4） |

| 内容 | 状态 |
|---|---|
| 公开推文的视频、GIF | 支持 |
| 公开推文的图片 | 支持，取原图 |
| 一条推文多个视频 | 展开为列表，每个视频一个条目 |
| 年龄限制、仅登录可见的推文 | 不支持，报 `login_required`；目前带 Cookie 也无效 |
| 引用推文里的视频 | 不支持，需打开被引用推文的链接 |
| 直播（Broadcast）、Spaces 音频 | 不支持 |
| 用户主页、时间线 | 不支持，交给通用嗅探 |

## 2. 下载方案总览

```mermaid
sequenceDiagram
    participant G as grab
    participant A as api.x.com
    participant S as x.com GraphQL
    participant V as video.twimg.com
    G->>A: POST /1.1/guest/activate.json
    A-->>G: guest_token
    G->>S: GET TweetResultByRestId（x-guest-token）
    S-->>G: 推文 JSON（正文、作者、媒体列表）
    G->>G: 媒体列表 → Formats / Entries / Images
    G->>V: 下载 MP4（支持分段与续传）
```

## 3. 关键步骤

1. **请求推文**：先用网页端脚本里的公开 Bearer 常量领取访客令牌，再带着它请求 `TweetResultByRestId`。端点 ID 与 `features` 对齐 yt-dlp，缺项时接口报错。
   - 两个请求都不带登录 Cookie：登录态与访客令牌混用会被拒。
2. **判定媒体**：`legacy.extended_entities.media` 是推文里的媒体列表，每项 `type` 为 `video`、`animated_gif` 或 `photo`。
   - 链接指定了 `/video/N` 或 `/photo/N`：只取第 N 项。
   - 只有一个视频或 GIF：直接成为可下载的视频。
   - 多个视频：展开为条目，链接是 `.../status/<ID>/video/<N>`，之后逐个再解析。
   - 只有图片：成为图集，图片地址加 `?name=orig` 取原图。
3. **元数据**：标题取推文正文，去掉指向媒体自身的 `t.co` 短链，正文为空时用 `Post by @用户`。作者取显示名，发布时间取 `created_at`。推文含多个媒体时，ID 带序号（如 `158_3`），避免文件名相撞。

## 4. 格式与流

`video_info.variants` 转成 Format：

| 来源 | Format ID | 说明 |
|---|---|---|
| `video/mp4` | `mp4-<高度>`，如 `mp4-1080` | 音画合一的直链，通常有 270p 到 1080p 多档 |
| `application/x-mpegURL` | `hls` | HLS 清单，需要 ffmpeg 转存 |

- 自动选择总是挑最高的 MP4 直链，不需要 ffmpeg。规则见 [一条命令怎么跑](../flow.md)。
- GIF 转成的 MP4 没有声音，Format 的类型标为纯画面。
- 分辨率从地址里的 `/<宽>x<高>/` 读取，读不到时用 `original_info`。

## 5. 字幕

无。接口不返回字幕，`grab text` 走语音识别。

## 6. 鉴权与 Cookie

不需要。接口只返回访客可见的内容，grab 不对它发送登录态。

## 7. 失败模式

| Code（退出码） | 触发条件 | 用户该怎么做 |
|---|---|---|
| `not_found`（4） | 推文不存在或已删除（应答里没有推文）；推文没有视频和图片；`/video/N` 超出媒体数 | 确认链接 |
| `login_required`（5） | 接口答 `TweetTombstone` 或 `TweetUnavailable`：年龄限制、受保护账号 | grab 目前无法下载 |
| `site_changed`（8） | 接口拒绝请求（400、403、404）或应答结构变了；视频项里没有可用的流 | 装上 yt-dlp 会自动改用它；仍失败则报告问题 |

HTTP 状态码的通用分类见 [错误与退出码](../errors.md)。

## 8. 外部依赖与脆弱点

- 接口没有公开文档，端点 ID、`features` 与 Bearer 常量都可能更换，更换时只需改 `api.go`。
- 能拿到哪些推文取决于 X 对访客开放的范围。敏感内容、受保护账号拿不到。
- 推测：频繁请求可能触发 429，按 `rate_limited`（6）处理。
