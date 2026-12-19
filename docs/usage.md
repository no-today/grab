# 使用手册

把 `URL` 换成视频地址，保留引号。比如下载一条视频，只要运行 `grab "https://youtu.be/jNQXAC9IVRw"`。

| 想要 | 运行 | 得到 |
|---|---|---|
| 下载视频 | `grab "URL"` | 文件路径 |
| 读文字稿 | `grab text "URL"` | 带时间的正文 |
| 看画面 | `grab frame "URL"` | 一张标有时间的概览图 |
| 查详情 | `grab info "URL"` | 标题、时长、画质、字幕和章节，或列表里的每条链接 |

直接运行 `grab` 看这四种用法。下载选项和通用设置见 `grab --help`，其他命令后面也可以加 `--help`。帮助会跟随[终端语言](runtime.md#帮助语言)显示中文或英文。

## 下载视频

```sh
grab "URL"                           # 视频，能下到的最高画质，MP4
grab "URL" --audio                   # 只要音频
grab "URL" --quality medium          # 中间一档画质，low 为最低
grab "URL" --quality 720             # 720p
grab "URL" -o ~/Movies               # 存到指定目录
```

`high`（默认）、`medium`、`low` 按每个视频实有的清晰度取最高、中间、最低一档。比如有 2160p、1080p、720p、360p 四档时，`medium` 取 1080p。写数值时，没有这一档就取更低的最近一档，全都更高就取最低的。`grab info "URL"` 列出有哪些档位。抖音有时只给一档 1080p，grab 会警告，过一会儿重试可能拿到其他档位。

成功后输出文件路径，文件名是「标题 [视频 ID]」：

```
/Users/me/Downloads/Me at the zoo [jNQXAC9IVRw].mp4
```

已下载的会跳过（换画质重下要先删掉旧文件），中断的再跑一次就接着下。

**字幕**

```sh
grab "URL" --subs ""                 # 本次不下载字幕，即使配置里开启了嵌入
grab "URL" --audio --subs en         # 音频和单独的英文字幕文件
grab "URL" --subs zh,en --embed-subs=false  # 视频和单独的中英文字幕文件
grab "URL" --subs zh --embed-subs    # 把中文字幕放进 MP4 里
grab "URL" --subs-only               # 只下载字幕，优先用配置中的语言，没设置就下载全部
grab "URL" --subs-only --subs zh     # 只下载中文字幕
```

`--embed-subs` 和 `--subs-only` 都优先使用指定或配置的语言，未指定时选择全部。单独使用 `--audio` 会忽略配置中的字幕设置。

**频道、播放列表、多个链接**

```sh
grab "https://www.youtube.com/@AndrejKarpathy" --limit 5    # 前 5 条，频道即最新 5 条
grab "URL1" "URL2"
grab - < urls.txt                                            # 每行一个链接
```

**自己挑清晰度**：先列出，再按 ID 下载。

```sh
grab info "URL" --json               # 在 formats 中查看格式 ID
grab "URL" -f 136+140                # 视频流 + 音频流
```

## 读文字稿

```sh
grab text "URL"
```

有字幕就用字幕，几秒出结果；没有字幕就在本机做语音识别，要等几分钟，识别过的会缓存。输出长这样：

```
# [1hr Talk] Intro to Large Language Models
Andrej Karpathy · 2023-11-22 · 59m48s · https://www.youtube.com/watch?v=zjkBMFhNj_g
text from: auto_subtitle (en)
chapters:
  [00:00:00] Intro: Large Language Model (LLM) talk
  [00:00:20] LLM Inference
  …

[00:00:00] hi everyone so recently I gave a 30-minute talk on large language models …
```

不写标点的中文字幕（多见于影视对白）每句单独一行，停顿 5 秒以上另起一段。

`text from` 说明文字的来源，也就是该信几分：`subtitle`（作者字幕）最可靠，`auto_subtitle`（平台自动字幕）次之，`speech`（本机识别）容易写错人名和同音字。

**常用**

```sh
grab text "URL" --from 30:00 --to 40:00     # 只读一段
grab text "URL" --plain                     # 只要正文
grab text "URL" --srt > video.srt           # 导出字幕文件
grab text "URL" --lang en                   # 优先用英文字幕
```

`--lang` 设置字幕偏好。找不到指定语言时，grab 会提示改用了哪种字幕或语音识别。提示写到标准错误，导出的纯正文和 SRT 保持干净。

**识别结果不对时**

```sh
grab text "URL" --speech                    # 不用字幕，重新听一遍
grab text "URL" --speech --lang en          # 语言猜错了，指定为英语
```

**本地视频和录音**

```sh
grab text ./会议.mp4                        # 视频或录音，ffmpeg 能读的格式都行
grab text ./课程/*.mp4 --json               # 一次多个
grab text ./会议.m4a --srt > 会议.srt       # 生成字幕，下次直接读它
```

先读旁边的同名字幕（`会议.srt`、`会议.zh.srt`、`会议.简体.ass`，也支持 `.vtt`；UTF-8、UTF-16、GBK、Big5 和日韩文编码自动识别），再读文件内嵌的字幕，都没有才在本机识别。用 `--speech` 跳过字幕。识别结果按文件内容缓存，改名或移动后不用重新识别。文件不会上传。录音没有画面，不能用 `--scenes` 和 `--screen`。

**电影里的字幕**

```sh
grab info ./电影.mkv                        # 列出字幕和序号
grab text ./电影.mkv --lang zh --srt > 电影.srt
grab text ./电影.mkv --track 2              # 同一语言有几条时，按序号选
```

字幕取出后会缓存，再次读取不用等。多数 mkv 带字幕索引，放在 NAS 上的大片也只要几秒到几十秒；没有索引的要读完整个文件，会显示进度和剩余时间。

只翻译外语对白的字幕（标着 forced）排在最后，不会被优先选中；如果它只有零星几句，会跳过并说明，改用其他字幕或语音识别。`--track` 可以指定读它。蓝光和 DVD 的字幕常是图片，读不出文字，`grab info` 会单独列出，`grab text` 会提示并改用语音识别。烧录在画面里的字幕只能用 `--screen` 识别。

**内容在画面上时**（幻灯片、录屏、贴字视频）

```sh
grab text "URL" --scenes                    # 标出画面在哪里切换
grab text "URL" --screen                    # 读出画面上的字（仅 macOS）
```

`--scenes` 需要保留时间，不能和 `--plain` 同用。`--srt` 只导出字幕，不能和 `--plain`、`--scenes` 或 `--screen` 同用。

画面切换和画面文字会插入文字稿。

```
[00:30:09] (scene change)
[00:30:09] (on screen) Let's try to roughly guess/impute the valuation for Series A and B …
```

`--screen` 会略去口播已经念过的字，也会尽量滤掉球衣、招牌上的字。20 秒以上没人说话的地方，不加参数也会标出 `(no speech for …)`。

## 看画面

输出是图片路径。远程视频优先按需读取，链接没有时长时用 FFmpeg 探测。若站点不支持分段读取，无法定位画面时可以先下载，再用本地文件截图。

```sh
grab frame "URL"                            # 默认一张概览图，最多 4 列 3 行，每格标时刻
grab frame "URL" --at 39:48                 # 一张
grab frame "URL" --at 39:48,41:10           # 几张
grab frame "URL" --around 39:48             # 前后 3 秒，每秒一张，共 7 张
grab frame "URL" --grid 3x2                 # 自选布局，3 列 2 行
```

文字稿里的 `[00:39:48]` 可以直接粘贴给 `--at`，要加引号。

**一段区间**

```sh
grab frame "URL" --from 39:40 --to 42:00     # 这一段的概览
grab frame "URL" --every 10s                # 从头开始每 10 秒一张，最多 30 张
grab frame "URL" --from 39:40 --to 42:00 --every 10s    # 每 10 秒一张
grab frame "URL" --scenes --grid 4x3                     # 幻灯片，保留起始画面和最多 11 次明显切换
```

概览图的行列各为 1 到 10。`--grid 6x6` 最多取 36 个画面，短片中落在同一秒的时刻会合并。

按时刻（`--at`）和按间隔（`--every`）二选一，一次最多 30 张。`--around` 和 `--to` 超过片尾时，自动取到片尾。

**其他**

```sh
grab frame ./video.mp4 --at 1:30            # 本地文件
grab frame "URL" --at 39:48 --size 2048     # 字太小，放大
grab frame "URL" --at 39:48 -o ./shots      # 存到指定目录，默认在缓存里
```

## 完整例子

**总结一个视频**

```sh
grab text "URL" --plain | llm "总结主要观点"
```

`llm` 换成你用的任何命令行 AI 工具。

**找到讲座里的一张图表**

以上面那场讲座为例（`URL` 是 `https://www.youtube.com/watch?v=zjkBMFhNj_g`）：

```sh
grab text "URL" | grep -i "plot"                         # 1. 00:30:46 那段说到画图
grab frame "URL" --from 30:46 --to 31:32 --grid 3x2      # 2. 拼板里 00:31:14 那格是图表
grab frame "URL" --at 31:14 --size 2048                  # 3. 取大图
```

**看懂一个没人说话的视频**

```sh
grab frame "URL"
grab text "URL" --screen
```

**批量导出文字稿**

```sh
grab text - --json < urls.txt > transcripts.jsonl
```

## 给脚本和 AI 用

四种用法都支持 `--json`。下面的命令会列出完整格式，省略临时下载链接和请求头。需要这些信息时用 `grab info "URL" --urls`，请勿分享输出。

```sh
grab info "URL" --json
```

- 结果走 stdout，进度和警告走 stderr，可以放心接管道，`--json` 也一样。stderr 是终端时进度条在一行内刷新，重定向后改为每 10% 一行纯文本。
- 下载和转文字批量运行时一个链接一行，失败的也有一行：`{"url": "…", "error": {"code": "not_found", "message": "…"}}`。
- `grab info --json` 带 `"partial_formats": true` 时，站点这次没给出全部画质，稍后重试可能拿到其他档位。
- 退出码区分失败原因，见[错误与退出码](errors.md)。
- `make setup` 会给 Claude Code、Codex 装上 grab 的 skill，直接对它们说「总结这个视频」加链接即可。

## 设置默认值

常用参数写进 `~/.config/grab/config`，以后不用每次敲：

```
output = ~/Downloads
subs = zh,en
embed-subs = true
quality = medium
cookies-from-browser = chrome
```

`quality` 不写就是 `high`。`cookies-from-browser` 让 grab 使用浏览器里的登录状态（仅 macOS），推荐配置默认不开。B 站的字幕和高清需要它。其余设置见[运行环境](runtime.md)。

## 做不到的

- 抖音、`--screen` 和读取浏览器登录状态只能在 macOS 上用。
- 本地文件里以图片存储的字幕（PGS、VobSub）读不出文字。
- X 上需要登录才能看的视频拿不到。
- 语音识别按开头 30 秒判断语言，中英混讲的视频，另一种语言的部分会识别得很差。

## 常见报错

| 退出码 | 含义 | 怎么办 |
|---|---|---|
| 5 | 需要登录 | 加 `--cookies-from-browser chrome` |
| 6 | 被站点限流 | 等一会儿，或登录后重试 |
| 7 | 地区限制 | 加 `--proxy http://127.0.0.1:7897` 换地区 |
| 9 | 缺少程序 | `brew install ffmpeg whisper-cpp`；部分 YouTube 视频还需要 bun、deno 或 node |
| 10 | 网络错误 | 检查网络和代理 |
