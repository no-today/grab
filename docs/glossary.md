# 术语表

## 通用

| 术语 | 意思 |
|---|---|
| 解析器 / Extractor | 一个站点的解析代码，把链接变成 `Media` |
| 注册表 / Registry | 持有全部解析器，按链接分配给认领它的解析器 |
| 通用嗅探 / generic | 没有解析器认领时的兜底，从网页里找媒体地址 |
| 直链 | 直接指向媒体文件的 URL，一次 GET 就能下载 |
| HLS / DASH | 把视频切成许多小段、用一个清单文件（`.m3u8` / `.mpd`）列出的流媒体格式 |
| remux / 合流 | 只换封装、不重新编码。合流是把分开的画面和声音合成一个文件 |
| Range 请求 | 只请求文件的某一段字节，用于分段并发和续传 |
| Netscape Cookie 格式 | 一种通用的 Cookie 文本格式，浏览器扩展和 yt-dlp 都能导出 |
| Segment | 带起止时间的一段文字，字幕和语音识别结果都由它组成 |
| DRC | 动态范围压缩，一种音量被压平的音轨，选音轨时排在后面 |
| 浏览器层 / PageRunner | 在真实浏览器页面里执行脚本的扩展点，给必须由页面签名请求的站点用。grab 在 macOS 上以系统 WebKit 实现（`internal/webkit`） |
| L2 / CLAUDE.md | 每个代码目录里的说明文件，每个源文件一行，`TestGEB` 检查它列全了文件 |

## YouTube

| 术语 | 意思 |
|---|---|
| innertube | YouTube 内部的 API，`/youtubei/v1/player` 返回视频的流列表 |
| 客户端身份 | 请求时自称的客户端（网页、电视、visionOS），不同身份拿到的流不同 |
| n / sig 挑战 | 流地址上的两道加密。不解开 n 会被限速，不解开 sig 会 403 |
| signatureCipher | 流地址被加密时，接口返回的是这个字段而不是 `url` |
| signatureTimestamp / sts | 播放器 JS 的版本号，请求时要带上，否则答案对不上 |
| ejs | yt-dlp 维护的 n/sig 求解脚本，grab 内嵌它 |
| itag | YouTube 给每种流规格的编号 |
| visitorData | 访客标识，请求播放接口时带上 |
| SAPISIDHASH | 用登录 Cookie 算出的授权头 |
| SABR / PO token | YouTube 新的流协议和配套的防滥用令牌，grab 不支持 |

## Bilibili

| 术语 | 意思 |
|---|---|
| BV 号 / av 号 / cid | 稿件 ID 的两种写法；cid 是稿件里某一 P 的 ID |
| WBI 签名 | B 站接口要求的请求签名，密钥从 `nav` 接口取 |
| buvid3 / buvid4 | 访客指纹 Cookie，没有时接口容易风控 |
| playurl | 返回流地址的接口 |
| qn / fnval | playurl 的参数：画质编号、要哪种流格式 |
| durl | 老式的整段文件地址，与 DASH 分离流相对 |
| PGC | 番剧、电影等版权内容，走单独的接口 |
| bcc | B 站的 JSON 字幕格式，grab 转成 srt |

## 抖音 / TikTok

| 术语 | 意思 |
|---|---|
| aweme | 抖音和 TikTok 内部对一条作品的叫法 |
| SSR 数据 | 服务端渲染时内嵌在 HTML 里的 JSON，grab 直接读它 |
| `_ROUTER_DATA` / `__UNIVERSAL_DATA_FOR_REHYDRATION__` | 抖音和 TikTok 页面里存放 SSR 数据的变量名 |
| a_bogus | 抖音接口的请求签名，由页面里的风控脚本生成 |
| WAF 工作量证明 | TikTok 的反爬：页面先让浏览器算一个哈希谜题，算对才放行 |
| `tt_chain_token` | TikTok 的 Cookie，视频地址只对持有它的请求有效 |
