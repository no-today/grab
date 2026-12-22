# 运行环境

## 帮助语言

帮助、`grab info` 的详情标签和用法提示按顺序读取 `LC_ALL`、`LC_MESSAGES`、`LANG`，使用第一个非空值。三者都为空时，macOS 读取系统区域设置。中文环境显示简体中文，其余环境显示英文。标题等原始内容保留原文。终端语言不影响字幕和听写语言。

只切换一次可以这样运行。

```sh
LC_ALL=zh_CN.UTF-8 grab --help
LC_ALL=C grab --help
```

## 配置文件

默认值写在 `~/.config/grab/config`，每行一个 `名字 = 值`，名字就是命令行参数的长名：

```
output = ~/Downloads
subs = zh,en
cookies-from-browser = chrome
```

- 命令行参数优先于配置文件。下载可设置 `output`、`subs`、`embed-subs`、`quality`、`format` 和 `audio`。所有命令共用 `cookies`、`cookies-from-browser` 和 `proxy`。截图默认写入缓存，另存用 `grab frame "链接" -o ./shots`。
- 写错名字或值，按用法错误退出（退出码 2）。
- 路径也可以用 `GRAB_CONFIG` 指定；设置了 `XDG_CONFIG_HOME` 时默认位置是 `$XDG_CONFIG_HOME/grab/config`。`make setup` 在没有配置时写入推荐配置 `config.example`。

## 登录 Cookie

有些内容要登录才能看（B 站高清、YouTube 年龄限制）。两种给法：

- `--cookies-from-browser chrome`：直接读本机 Chrome 的 Cookie。支持 Chrome、Edge、Brave、Arc、Chromium，仅限 macOS。
- `--cookies FILE`：Netscape 格式的 Cookie 文件，浏览器扩展可以导出。

Cookie 放进共享 HTTP 客户端，解析和下载都会带上。后备工具 yt-dlp 不会收到这些 Cookie。

## 浏览器层

抖音的数据只给真实浏览器页面。macOS 上 grab 用系统自带的 WebKit 在后台打开作品页取数：不需要安装浏览器，不弹窗口，不留 Cookie，每条链接多花几秒。其他系统没有浏览器层，抖音报 `needs_runtime`。

## 后备解析

装了 [yt-dlp](https://github.com/yt-dlp/yt-dlp) 时，grab 自己解析不了的链接交给它，包括上千个 grab 没有专门支持的站点。它只给出地址，下载仍由 grab 完成。它匿名运行，不读你的 yt-dlp 配置。用到时标准错误会写明「改用 yt-dlp 解析」。

## 环境变量

| 变量 | 作用 |
|---|---|
| `GRAB_CONFIG` | 配置文件路径 |
| `GRAB_CACHE` | 缓存目录（识别模型、转写结果、从文件内取出的字幕、截图、画面切换与识字结果） |
| `GRAB_FFMPEG` | ffmpeg 路径，默认从 PATH 找 |
| `GRAB_JS_RUNTIME` | 指定 bun、deno 或 node，默认用找到的第一个 |
| `GRAB_YTDLP` | yt-dlp 路径，默认从 PATH 找；设为 `off` 停用后备解析 |
| `GRAB_WHISPER` | whisper-cli 路径 |
| `GRAB_WHISPER_MODEL` | 识别模型文件，默认自动下载到缓存目录 |

## 网络

- `--proxy URL` 指定代理，支持 http、https、socks5；不给时读系统代理环境变量。
- 超时、连接中断和服务器 5xx 自动重试，最多尝试 3 次。
- `-v` 把每个 HTTP 请求打印到 stderr，排查问题时用。
