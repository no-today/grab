---
name: grab
description: Use when an AI agent needs what a video says or shows, or the video itself — to read, summarize, quote, check or analyse a YouTube / Bilibili / Douyin / TikTok / X video (or any page with a video): its transcript, the text and pictures on screen, its chapters and metadata, or its video/audio files. Also transcribes local video and audio files (meetings, lectures, podcasts). Starts cheap (metadata, transcript) and looks at frames only where the transcript points. Covers costs, trust signals, output contracts and error codes.
---

# grab

A video link in; what it says, what it shows, its metadata or its files out.
Results go to stdout, progress and warnings to stderr. Nothing prompts.

## How to look at a video

Spend tokens where the answer is. Stop as soon as the question is answered.

1. **Size it up** — `grab info URL --json` (~1k tokens, seconds).
   `duration` says how much there is. `chapters` is a free outline: decide what to read.
   Empty `subtitles` means step 2 transcribes locally and takes minutes: tell the user first.
2. **Read** — `grab text URL`. About 300 tokens per minute of Chinese speech, 200 of English.
   Up to ~10 minutes read it all; beyond that read the chapters you need with `--from`/`--to`.
3. **Look where the text points** — take frames only when one of these shows up:
   - the speaker points at something: "look at this table", "如图", "this slide";
   - `(no speech for …)` lines: the picture carries that part;
   - slides, code, charts, a product on screen, or a silent / music video;
   - a name or number from `speech` you are about to quote.
4. **Report** — cite `[hh:mm:ss]`, say where the text came from (`source`), and give the frame
   paths you relied on.

| you need | do |
|---|---|
| the gist | `info` → `text` (read by chapter if long) |
| a quote or a claim | `text --json`, search `segments`, cite `start` |
| what a slide, table or code shows | `text --screen` (its text), then `frame --at T` (its layout) |
| where the picture changes | `text --scenes`, or `frame --scenes --grid 4x3` |
| a silent, music or short clip | `text --screen`, `frame` |
| to check a word heard in speech | `frame --around T --grid 4x2` |
| several videos, a channel | `info "youtube.com/@x"`, then `text --limit N --json` |
| the file | `grab URL`, `grab URL --audio` |

## What it costs

| command | wait | tokens |
|---|---|---|
| `info --json` | 1–5 s | ~1k |
| `text`, with subtitles | 1–5 s | ~200–300 per minute of speech |
| `text`, no subtitles (local speech to text) | 1/10–1/6 of the video's length, cached after | same |
| `text --scenes` | +10–60 s per hour of video | ~10 per mark |
| `text --screen` (macOS) | ~0.3 s per frame read; ≤3 min videos read 1 frame/s | 50–150 per slide |
| `frame` (12 moments, one image) | 2–10 s | ~600 |
| `frame --at T` | 1–4 s per frame | ~800; ~1.8k with `--size 2048` |

Reading the text of 30 slides costs ~3k tokens; looking at 30 frames ~24k. Read first, look second.

## Reading a transcript

```
# Title
Author · 2024-05-11 · 57m3s · https://…
text from: speech (zh)                    ← subtitle > auto_subtitle > speech (local ASR)
no speech: nothing is said …              ← music or silence only: go straight to frames
warning: speech recognition repeated …    ← text near these times is unreliable
screen: 12 passages of on-screen text     ← with --screen
scenes: 31 picture changes marked         ← with --scenes
chapters:
  [00:00:00] Intro

[00:00:00] paragraph of speech …          ← one paragraph per 20–45 s, split at pauses; unpunctuated Chinese keeps one line per cue
[00:09:30] (no speech for 40s: the picture may carry this part)
[00:39:48] (scene change)
[00:39:49] (on screen) 第三周课表 周一 …   ← text shown, not said
```

- `source: speech` gets homophones wrong in Chinese (编程 → 变成). Check names and numbers
  against `(on screen)` lines or a frame before quoting them.
- whisper picks one language from the first 30 s; other-language passages come out garbled.
  Rerun with `--speech --lang en` (or zh, ja…) when the guess is wrong.
- Speech timestamps drift a few seconds: use `--around` or a grid, not a single `--at`.
- `(no speech …)` also covers music: `[Music]`, `*music*` and the like are not counted as speech.
- `(on screen)` lines leave out what the speech already says. In live footage, text that does not
  stay put (jersey, shop signs) is dropped; a logo that stays put still shows up once.

```sh
grab text URL --from 30:00 --to 40:00   # one stretch (also with --json)
grab text URL --scenes --screen         # marks where the picture changes, and its text
grab text URL --json                    # see the contract below
grab text URL --plain                   # paragraphs without header or timestamps
grab text URL --srt                     # individual timed cues
grab text URL --lang en,zh              # prefer these subtitles; --speech ignores subtitles
```

Local files work too: `grab text ./meeting.mp4` (or `.m4a`, `.mp3`…): it uses a subtitle
file next to it (`meeting.srt`, `meeting.en.vtt`, `meeting.chs.ass`), then subtitles inside the file, then speech to text.
For a movie run `grab info ./movie.mkv` first: it numbers the subtitle tracks, `grab text --track N` reads
one. A track that only covers foreign dialogue is skipped with a warning. Subtitles inside a file usually take
seconds, but some `.mkv` files must be read to the end: minutes on a network drive, with progress on stderr;
cached after. Image subtitles (Blu-ray, DVD) cannot be read, so `text` transcribes, which takes minutes: ask first.
In JSON, `url` is the path, `site` is `file`, and `audio_only` means there is no picture: skip frames,
`--scenes` and `--screen`.

Check stderr or JSON `warnings` when none of the requested subtitle languages is available.
Scene marks need timestamps, so omit `--plain` with `--scenes`. Use `--srt` without
`--plain`, `--scenes` or `--screen`.

Speech to text runs for minutes: run it in the background and watch stderr, which says why it
fell back to speech and prints a line every 10% with the time left. Silence for minutes means
stuck. A one-time 550 MB model download comes first. Results are cached.

## Looking at frames

```sh
grab frame URL                                     # default 4x3 overview, up to 12 labelled moments
grab frame URL --scenes --grid 4x3                 # first frame and up to 11 major picture changes
grab frame URL --from 39:40 --to 42:00             # a stretch
grab frame URL --around 39:48 --grid 4x2           # ±3 s around a moment
grab frame URL --at 39:48,41:10                    # exact moments; paste [00:39:48] as is
grab frame URL --at 39:48 --size 2048              # small print
grab frame URL --from 10:00 --to 20:00 --scenes    # one frame per picture change
grab frame ./video.mp4 --at 1:30                   # a local file
```

Scan with a grid, then take the moment you need with `--at`. stdout gives image paths: read them.
Only the needed part of the video is fetched; a file saved by `grab URL` is used instead; frames
are cached. Overview grids allow 1–10 columns and rows. Short clips can have fewer cells.
Choose either `--at` or `--every` for up to 30 frames. `--around` and `--to` stop at the end of
the video. Invalid options exit with code 2.
`--scenes` suits slides and screen recordings; on live footage it warns: use `grab frame URL` there.

## Metadata, lists, files

```sh
grab info URL --json              # formats and metadata; signed links omitted unless --urls
grab info "youtube.com/@handle"   # a channel or playlist: numbered entries with URLs
grab URL                          # best quality video as MP4; can be large
grab URL --quality medium         # or low, relative to what the video offers; or 720
grab URL --audio                  # audio only
grab URL --subs-only              # only subtitles, configured languages or all
grab URL --subs ""                # skip subtitles even if embedding is configured
grab URL --audio --subs en        # audio plus a separate English subtitle file
grab URL -o DIR --json            # {"url","site","id","title","files":[paths]}
grab text - --json < urls.txt     # links from stdin, one JSON line each, failures included
```

User settings in `~/.config/grab/config` apply (output folder, subtitles, quality, browser sign-in).
A file already saved is skipped whatever its quality: delete it to fetch another one.
`"partial_formats": true` in `info --json`, or a "not all quality levels" warning when downloading
(Douyin does this at times): the site held back some levels. Tell the user, or retry later.

## Output contract

`grab text --json`, one line per link (times in seconds):
```json
{"url":"…","site":"YouTube","id":"…","title":"…","author":"…","published":"2020-10-21T00:00:00Z",
 "duration":406,"lang":"zh","source":"speech",
 "warnings":["speech recognition repeated itself at 00:09:31; …"],
 "chapters":[{"start":0,"title":"Intro"}],
 "quiet":[{"start":570,"end":610}],
 "scenes":[2388],
 "screen":[{"start":2389,"end":2410,"text":"第三周课表 …"}],
 "segments":[{"start":0,"end":29.98,"text":"大家好…"}]}
```

`grab frame --json`: per frame `{"at","time","path","w","h"}` (`"score"` with `--scenes`);
for an overview or explicit `--grid`, one `{"path","w","h","cols","rows","cells":[{"at","time"}]}`.

A failed link is `{"url":"…","error":{"code":"…","message":"…"}}`; with several links the exit
code is that of the first failure.

## Errors and exit codes

| exit | code            | what to do |
|------|-----------------|------------|
| 1    | failed          | unclassified: the site refused (e.g. HTTP 403) or FFmpeg/whisper failed; read the message, retrying rarely helps |
| 2    | (usage)         | fix the command; the message says how, `grab <command> --help` has the rest |
| 3    | unsupported     | not a video link or media file grab understands, or a subtitle file in an unknown encoding (try `--speech`) |
| 4    | not_found       | deleted, private, wrong ID, or no subtitles/speech |
| 5    | login_required  | ask the user to sign in in Chrome and whether grab may use that sign-in, then add `--cookies-from-browser chrome` (macOS) |
| 6    | rate_limited    | wait and retry later; signing in helps on YouTube |
| 7    | geo_blocked     | needs a proxy in an allowed region (`--proxy URL`) |
| 8    | site_changed    | the site changed; report it, grab needs an update |
| 9    | needs_runtime   | a tool is missing: FFmpeg (frames, merging), whisper.cpp (`brew install whisper-cpp`), a JS runtime, or macOS (Douyin, `--screen`) |
| 10   | network         | retry; check the proxy |

## Limits

- macOS only: Douyin (loads the page in the system WebKit) and `text --screen` (Vision).
- Other sites: with `yt-dlp` installed, links grab cannot read itself are resolved by it (stderr says so, `info --json` has
  `"via":"yt-dlp"`). It runs signed out. If such a site fails with exit 3, 4 or 8 and `yt-dlp` is missing, suggest installing it.
- TikTok may be blocked by region. Bilibili subtitles and >480p need the user signed in to
  Bilibili in Chrome and `--cookies-from-browser chrome`. X: public posts only, no subtitles, so `grab text` transcribes.
