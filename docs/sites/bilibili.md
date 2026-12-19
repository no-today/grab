# Bilibili 下载方案

> **一句话**：调用 B 站 Web 接口：先取稿件信息，再带 WBI 签名请求 playurl，拿到分开的画面流和声音流，下载后用 ffmpeg 合并。番剧走单独的接口。

代码：`internal/sites/bilibili/`（bilibili.go 入口、api.go 网关、formats.go playurl 解析）。

## 1. 支持范围

`Match` 只看 URL 形态，不发请求（bilibili.go）。

| 形态 | 判定 | 结果 |
|---|---|---|
| 短链 `b23.tv/xxx`、`bili2233.cn/xxx` | 主机名为该域或其子域 | 跟随重定向展开，交还注册表重新路由 |
| `*.bilibili.com/...BVxxxxxxxxxx...` | 路径含 `BV[0-9A-Za-z]{10}` | 普通稿件 |
| `*.bilibili.com/video/av123` | 路径匹配 `(?i)/video/av(\d+)` | 普通稿件（以 aid 查询） |
| `*.bilibili.com/...?bvid=BV...` | 查询参数 `bvid` 非空（如 `player.bilibili.com/player.html?bvid=`） | 普通稿件 |
| `?p=N` | 与上三者组合 | 多 P 稿件的第 N P |
| `*.bilibili.com/bangumi/play/ssN` | `/bangumi/play/(ep\|ss)(\d+)` | 番剧整季，返回剧集条目 |
| `*.bilibili.com/bangumi/play/epN` | 同上 | 番剧单集 |

- 主机含子域：`www.`、`m.` 均命中（`extractor.HostIs`）。
- 多 P 稿件未带 `p`：返回条目列表，每条为 `https://www.bilibili.com/video/BV...?p=i`。
- 不支持：`player.html?aid=`、番剧 `/bangumi/media/mdN`、UP 主空间、收藏夹、合集/系列列表、直播、音频 `au`、课程 `cheese`、动态。它们不被 Match 命中，落入 generic 兜底。

## 2. 下载方案总览

```mermaid
sequenceDiagram
    participant G as grab (bilibili)
    participant S as b23.tv
    participant A as api.bilibili.com
    participant C as 视频 CDN
    opt 短链
        G->>S: GET 短链（跟随重定向）
        S-->>G: 最终 URL → env.Resolve 重新路由
    end
    opt Cookie 罐无 buvid3
        G->>A: GET /x/frontend/finger/spi
        A-->>G: data.b_3 / b_4 → 写入 buvid3 / buvid4
    end
    alt 普通稿件
        G->>A: GET /x/web-interface/view?bvid= | aid=
        A-->>G: bvid、pages[].cid、标题等
        G->>A: GET /x/web-interface/nav
        A-->>G: data.wbi_img.img_url / sub_url → mixin key
        G->>A: GET /x/player/wbi/playurl?bvid&cid&qn=127&fnval=4048&fnver=0&fourk=1&try_look=1&wts&w_rid
        A-->>G: data.dash.video[] / audio[] / dolby / flac（或 durl）
        G->>A: GET /x/player/wbi/v2?bvid&cid&wts&w_rid
        A-->>G: data.subtitle.subtitles[].subtitle_url、data.view_points[]
    else 番剧 ss / ep
        G->>A: GET /pgc/view/web/season?season_id= | ep_id=
        A-->>G: result.episodes[]（ep_id、cid）
        G->>A: GET /pgc/player/web/v2/playurl?ep_id&cid&qn=127&fnval=4048&...（无 WBI）
        A-->>G: result.video_info.dash
    end
    G->>C: Range 分段 GET（Referer: https://www.bilibili.com/）
    C-->>G: 视频 m4s、音频 m4s → ffmpeg 合流 MP4
```

## 3. 关键步骤

所有 API 请求经 `api.get`（api.go）：URL 前缀 `https://api.bilibili.com`，请求头 `Referer: https://www.bilibili.com/`、`Origin: https://www.bilibili.com`；UA 由 httpx 统一注入桌面 Chrome UA（httpx/client.go）。Cookie 来自共享 Cookie 罐。响应 `code != 0` 映射为分类错误；有 `result` 返回 `result`（PGC），否则返回 `data`。

1. **短链展开**（bilibili.go）。输入 b23.tv URL；`httpx.Expand` 跟随重定向取最终地址；输出交给 `env.Resolve`（注册表递归，深度上限 3）。
2. **访客指纹** `ensureVisitor`（api.go）。每次 Extract 新建 api 时调用；罐中已有 `buvid3` 即跳过。请求 `/x/frontend/finger/spi`，把 `data.b_3`、`data.b_4` 写成 `buvid3`、`buvid4`，作用于 `www.bilibili.com` 与 `api.bilibili.com`。失败静默忽略。
3. **稿件信息** `/x/web-interface/view`（bilibili.go）。输入 `bvid` 或 `aid`；输出 `bvid`、`title`、`owner.name`、`desc`、`pic`、`pubdate`、`pages[]`（`cid`、`part`、`duration` 秒）。不签名。
4. **WBI 密钥** `/x/web-interface/nav`（api.go）。取 `data.wbi_img.img_url`、`sub_url` 文件名主干，拼接后按 64 项置换表 `mixinTable` 取前 32 字符得 mixin key。未登录时 nav 返回 -101，但 `wbi_img` 仍在，代码不检查 code。每个 api 实例首次 `signed` 时加载一次。
5. **WBI 签名** `wbiSign`（api.go）。参数值剔除 `!'()*`，追加 `wts`=Unix 秒；键排序，以 `%20` 编码空格拼成查询串，接 mixin key 取 MD5 作 `w_rid`。测试向量见 api_test.go。
6. **稿件取流** `/x/player/wbi/playurl`（bilibili.go），WBI 签名。参数 `bvid`、`cid` 加 `playQuery`：`qn=127`（请求最高画质）、`fnval=4048`（DASH+HDR+4K+杜比+8K+AV1）、`fnver=0`、`fourk=1`、`try_look=1`（未登录试看高画质）。
7. **番剧信息** `/pgc/view/web/season`（bilibili.go）。`ss` 用 `season_id`，`ep` 用 `ep_id`；输出 `title`、`evaluate`、`cover`、`episodes[]`（`ep_id`、`cid`、`title`、`long_title`、`duration` 毫秒、`pub_time`）。ss 只返回条目，不取流。
8. **番剧取流** `/pgc/player/web/v2/playurl`（bilibili.go）。参数 `ep_id`、`cid` 加 `playQuery`，不签名；解析 `result.video_info`。

## 4. 格式与流

- `playFormats`（formats.go）优先读 `dash`：
  - 视频：`dash.video[]` → `Kind=Video`，ID 为「画质号-编码族」（如 `80-avc`、`120-hevc`、`127-av1`），`Note` 取 `accept_description` 中文画质名，含宽高、帧率、码率。
  - 音频：`dash.audio[]` + `dash.dolby.audio[]` + `dash.flac.audio` → `Kind=Audio`，ID 为音质号（30216/30232/30280，30250 杜比全景声，30251 Hi-Res）。
  - 地址取 `baseUrl`，缺省取 `base_url`。主地址是 PCDN 节点（`os=mcdn`，或不在 `bilivideo.com`、`bilivideo.cn`、`akamaized.net` 下）时，改用 `backupUrl`（或 `backup_url`）里的第一个官方镜像；没有官方镜像则保留主地址。协议一律 `HTTPS` 直链。
- 无 `dash` 时退回 `durl`（formats.go）：仅单段可用，产出一条 `Kind=AV` 的 flv 或 mp4；多段 durl 返回空，最终报 site_changed。
- 清晰度与登录：代码只请求 `qn=127`，实际返回哪些画质由 B 站按账号决定。推测：未登录约 480P/试看 1080P，登录 1080P，大会员 1080P+/4K/HDR/杜比视界/8K 与杜比、Hi-Res 音轨。代码不区分，只解析返回内容。
- 交给 download：`Media.Headers = {Referer: https://www.bilibili.com/}`，取流、取字幕都带此头（`Media.HeadersFor`）。Format 无自带头。推测：CDN 缺 Referer 会返回 403。
- 选择：选流规则见 [一条命令怎么跑](../flow.md)。杜比（ec-3）、Hi-Res（flac）不是 AAC，自动选择时不会选中，需 `-f 视频ID+音频ID` 显式指定。
- 取流：B 站 CDN 支持分段下载与续传。
- 合流（download/ffmpeg.go）：`ffmpeg -i video -i audio -map 0:v:0 -map 1:a:0 -c copy -movflags +faststart out.mp4`，无损封装，完成后删除分轨文件。

## 5. 字幕与章节

- 仅普通稿件取字幕；番剧不取。
- 端点 `/x/player/wbi/v2?bvid&cid`，WBI 签名（bilibili.go）。读 `data.subtitle.subtitles[]`：`subtitle_url`（`//` 开头补 `https:`）、`lan`、`lan_doc`、`type`。
- `lan` 以 `ai-` 开头或 `type==1` 记为自动字幕；语言去掉 `ai-` 前缀。`Ext="bcc"`。
- B 站只向登录用户返回字幕（代码注释断言）；该请求任何失败都返回空列表，不影响视频。
- 章节取同一应答的 `view_points[]`（`from` 秒、`content`）；没有时读简介里的时刻目录。番剧不取章节。
- bcc 是 JSON：`body[]` 的 `from`、`to`（秒，浮点）、`content`。`subtitle.parseBCC` 转为 Segment（毫秒四舍五入）。
- 落盘时 bcc 转为 srt（download/subtitles.go），文件名「主干.语言[.auto].srt」；`grab text` 直接解析 bcc 为文字（transcript/transcript.go）。

## 6. 鉴权与 Cookie

- 来源二选一或并用：`--cookies cookies.txt`（Netscape 格式）或 `--cookies-from-browser chrome[:配置名]`（cli/cli.go）。两者灌入同一 Cookie 罐，API 与取流共享。
- `browsercookie.Load` 读取 macOS 上 Chrome/Edge/Brave/Arc/Chromium 的 Cookies 库全部条目（不按域过滤），钥匙串密钥解密 v10 值。非 macOS 报错。
- 关键 Cookie：`SESSDATA` 决定登录态（推测：B 站以它识别账号；代码不显式读取任何登录 Cookie）。`buvid3`/`buvid4` 由代码自动补齐；浏览器 Cookie 中已有 `buvid3` 时沿用。
- 需要登录的场景：字幕、高画质、番剧会员集、充电专属、仅 UP 主可见稿件。未登录 + 普通稿件可下载低画质。

## 7. 失败模式

| Code（退出码） | 触发 | 用户动作 |
|---|---|---|
| not_found (4) | 业务码 -404、62002、62004；`?p=N` 超出分 P 数；番剧无剧集；ep 不在剧集列表 | 核对链接/分 P；稿件可能已删或审核中 |
| login_required (5) | 业务码 -101、-403、62012、87008；番剧 playurl 无可用流（bilibili.go，一律视为会员限制） | `--cookies-from-browser`，必要时用大会员账号 |
| rate_limited (6) | 业务码 -352、-412；API 返回 HTTP 412（api.go） | 稍后重试，或带 Cookie |
| geo_blocked (7) | 业务码 -10403、6002003 | `--proxy` 换到可用地区 |
| site_changed (8) | 其余非零业务码（带原文）；`pages` 为空；nav 无 `wbi_img`；稿件 playurl 解析出零个格式；bcc 解析失败 | 升级 grab 或报告问题 |
| needs_runtime (9) | 分离音视频合流时找不到 ffmpeg | 安装 ffmpeg 或设 `GRAB_FFMPEG` |
| network (10) | 网络错误、5xx 重试耗尽 | 检查网络/代理 |

HTTP 状态码的通用分类见 [错误与退出码](../errors.md)；B 站额外把 412 映射为 `rate_limited`。

## 8. 外部依赖与脆弱点

- ffmpeg：DASH 分轨合流必需；仅单段 durl 无需。
- WBI：`mixinTable` 硬编码自 B 站前端 JS，B 站改表或改签名算法即全部 `signed` 请求失败（报 -352 或 site_changed）。
- 风控：依赖 `finger/spi` 产出 buvid；该接口失败被静默忽略，后续可能触发 -352。
- 固定 UA 为 Chrome 143 桌面版；`Accept-Language: en-US`。
- `fnval=4048` 位组合与 `try_look` 语义来自社区逆向，B 站可随时调整。
- CDN：每条流只选定一个地址，`backupUrl` 只用来替换 PCDN；选定的节点慢或 403 时无替代。
- playurl 直链带时效签名，过期后需重新解析（推测：约 2 小时）。
- 番剧 playurl 返回空时一律报 login_required，可能掩盖其他原因。
