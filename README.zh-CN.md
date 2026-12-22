# grab

[English](README.md) · 简体中文

给一个视频链接，拿到它说了什么、画面上有什么，或者视频文件本身。

grab 是给人和 AI agent 用的命令行工具。支持 YouTube、B 站、抖音、TikTok 和 X，也会尝试提取其他网页里的视频。

```sh
grab "链接"          # 下载视频
grab text "链接"     # 转成文字
grab frame "链接"    # 生成一张画面概览图
grab info "链接"     # 查看标题、时长、字幕和清晰度
```

## 为什么用 grab

- **有人说话就有文字稿。** 有字幕时读字幕，没有时用 whisper.cpp 在本机识别。
- **画面也能读。** `--scenes` 标出画面在哪里切换，`--screen` 补上幻灯片和贴字里没人念出来的文字。
- **只取需要的部分。** 站点支持时，从长视频里截一帧只下载一小段，不用下载整个文件。
- **脚本和 agent 可以放心调用。** 结果走 stdout，进度走 stderr。每条命令都有 `--json`，退出码说明失败原因。

文字稿长这样：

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

## 安装

grab 在 macOS 上开发。Linux 和 Windows 可以编译，但没有测试过。

需要 Go 1.27 或更高版本。macOS 上运行：

```sh
brew install ffmpeg whisper-cpp
git clone https://github.com/no-today/grab.git
cd grab
make install        # 或 make setup（额外写入推荐配置与 AI skill）
```

`make install` 安装 `grab` 与 zsh 补全，不改写 shell 启动文件。`make setup` 还会写入推荐配置（`~/.config/grab/config`，已有则保留），并为本机已有的 AI 工具（Claude Code、Codex）装上 skill。推荐配置把文件存到 `~/Downloads`，嵌入中英文字幕，并下载最高画质，文件可能较大；想省空间可把 `quality` 设为 `medium`、`low` 或 `1080` 等数值，读取浏览器登录状态（默认关闭）也在这里开启。

只要命令本身，运行 `go install github.com/no-today/grab/cmd/grab@latest`。

| 程序 | 用途 |
|---|---|
| FFmpeg | 合并音视频、截图、语音识别 |
| whisper.cpp | 没有字幕的视频，首次使用会下载 550 MB 模型 |
| bun、deno 或 node | 部分 YouTube 视频，包括会员和年龄限制内容 |
| yt-dlp（可选） | grab 自己解析不了时的后备，另外支持上千个站点 |

## 支持的站点

| 站点 | 说明 |
|---|---|
| YouTube | 视频、播放列表和频道 |
| B 站 | 字幕和 480p 以上清晰度需要登录 |
| 抖音 | 仅 macOS；有时只给 1080p 一档画质，grab 会警告 |
| TikTok | 部分地区不可用 |
| X | 仅公开帖子 |
| 其他网页 | 尽力而为；装了 yt-dlp 时支持更多站点 |

不支持 TikTok、抖音、B 站和 X 的直播，也不支持 DRM 加密视频。

## 配合 AI agent

运行 `make setup` 之后，把链接发给 Claude Code 或 Codex，让它总结视频即可。[skill](skills/grab/SKILL.md) 会教它先读文字稿，只在必要处看画面，节省 token。

```sh
grab text "链接" --json                      # 文字稿，一行 JSON
grab text "链接" --screen                    # 加上画面文字（macOS）
grab frame "链接" --at 31:14 --size 2048     # 一张清晰的单帧
grab text - --json < urls.txt                # 批量处理
grab text ./会议.mp4                         # 本地视频或录音
```

## 隐私

grab 没有账号，也不收集使用数据。语音识别在本机运行。只有开启 `--cookies-from-browser`，grab 才会读取浏览器里的登录状态，并且只用于请求它所属的站点，不会交给 yt-dlp。

## 使用边界

只下载你有权下载的内容，并自行遵守版权法和各站点的条款。登录后，grab 能访问的内容不会超出你的账号权限。grab 与所支持的站点没有任何关联。

## 文档

从[文档首页](docs/README.md)读起，日常用法见[使用手册](docs/usage.md)，加站点见[新增一个站点](docs/add-a-site.md)。

某个站点失效时，请提 issue，附上链接和 `grab info "链接" -v` 的输出。日志里有请求地址，提交前先删掉私人信息。提交 PR 前请先运行 `make check`。

## 许可证

[MIT](LICENSE)。YouTube 挑战求解脚本来自 [yt-dlp/ejs](https://github.com/yt-dlp/ejs)，采用 [Unlicense](internal/sites/youtube/ejs/LICENSE)，其中打包了 meriyah（ISC）和 astring（MIT）。
