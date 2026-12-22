# grab

English · [简体中文](README.zh-CN.md)

Give it a video link. Get what the video says, what it shows, or the file itself.

grab is a command line tool for people and AI agents. It works with YouTube, Bilibili, Douyin, TikTok and X, and tries to find the video on other web pages.

```sh
grab "URL"          # download the video
grab text "URL"     # get a transcript
grab frame "URL"    # preview the video in one image
grab info "URL"     # see title, length, subtitles and quality levels
```

## Why grab

- **Transcripts for any video with speech.** grab uses subtitles when they exist. Otherwise it transcribes the audio on your machine with whisper.cpp.
- **It reads the picture too.** `--scenes` marks where the picture changes. `--screen` adds the text on slides and captions that nobody says aloud.
- **It fetches only what it needs.** Where the site allows it, one frame from a long video takes a small piece of the stream, not the whole file.
- **Scripts and agents can rely on it.** Results go to stdout and progress to stderr. Every command has `--json`, and the exit code tells you why something failed.

A transcript looks like this:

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

## Install

grab is developed on macOS. It also compiles for Linux and Windows, but those builds are untested.

You need Go 1.27 or later. On macOS:

```sh
brew install ffmpeg whisper-cpp
git clone https://github.com/no-today/grab.git
cd grab
make install        # or: make setup (also adds starter config and AI skills)
```

`make install` installs `grab` to Go's bin directory and adds zsh completion without touching your shell rc files. `make setup` additionally writes a starter config (`~/.config/grab/config`, if none exists) and installs the skill for the AI tools it finds (Claude Code, Codex). The starter config saves to `~/Downloads`, embeds Chinese and English subtitles, and downloads the best quality, so files can be large; set `quality` to `medium`, `low` or a number such as `1080` to save space, or enable browser sign-in (off by default).

For the command alone, run `go install github.com/no-today/grab/cmd/grab@latest`.

| Program | Needed for |
|---|---|
| FFmpeg | joining video and audio, frames, speech to text |
| whisper.cpp | videos without subtitles; the first run downloads a 550 MB model |
| bun, deno or node | some YouTube videos, including members-only and age-restricted ones |
| yt-dlp (optional) | a backup when grab cannot read a link itself, and over a thousand more sites |

## Sites

| Site | Notes |
|---|---|
| YouTube | videos, playlists and channels |
| Bilibili | subtitles and quality above 480p need a signed-in account |
| Douyin | macOS only; sometimes offers just one 1080p level, and grab warns you |
| TikTok | blocked in some regions |
| X | public posts only |
| Other pages | best effort; more sites with yt-dlp installed |

Live streams on TikTok, Douyin, Bilibili and X are not supported. Neither is DRM-protected video.

## With an AI agent

After `make setup`, give Claude Code or Codex a link and ask it to summarize the video. The [skill](skills/grab/SKILL.md) teaches it to read the transcript first and look at frames only where they matter, which keeps token use low.

```sh
grab text "URL" --json                      # transcript as one JSON line
grab text "URL" --screen                    # include text shown on screen (macOS)
grab frame "URL" --at 31:14 --size 2048     # one sharp frame
grab text - --json < urls.txt               # many links
grab text ./meeting.mp4                     # a local video or recording
```

## Privacy

grab has no account and no telemetry. Speech to text runs on your machine. grab reads your browser sign-in only when you turn on `--cookies-from-browser`. Each sign-in is then used only for requests to the site it belongs to, and is never passed to yt-dlp.

## Use it responsibly

Download only what you have the right to download. You are responsible for following copyright law and each site's terms. Signing in gives grab the access your account already has, nothing more. grab is not affiliated with any of the sites it supports.

## Documentation

`grab --help` and `grab <command> --help` follow your terminal language, English or Chinese. The [full documentation](docs/README.md) is in Chinese: user manual, architecture, and how to add a site.

When a site stops working, open an issue with the link and the output of `grab info "URL" -v`. Remove anything private first, because the log contains request addresses. Run `make check` before sending a pull request.

## License

[MIT](LICENSE). The YouTube challenge solver comes from [yt-dlp/ejs](https://github.com/yt-dlp/ejs) under the [Unlicense](internal/sites/youtube/ejs/LICENSE). It bundles meriyah (ISC) and astring (MIT).
