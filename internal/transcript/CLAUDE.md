module: internal/transcript/
level: L2
parent: /CLAUDE.md
members:
  transcript.go: Get 产出 Transcript（元数据、语言、来源、片段（去掉只有声音标注的）、章节、无口播区间；画面切换时刻与画面文字由调用方填入）；choose 按偏好语言 → 原声语言（自动字幕的语言）人工优先 → 首条人工轨挑字幕，Track 直接指定序号；标为 forced 且每分钟不足 3 条的轨视为残缺，记入 Warnings 后试下一条；内嵌字幕正文按文件标识缓存；只有图片字幕时记入 Warnings 并改走语音识别；无字幕时经 Downloader 取音频（本地文件直接使用）与模型、转 WAV、交 asr 转写，缓存原始识别结果于 <cache>/transcripts/<站点>/<ID>[.<识别语言>].json；SpeechLang 指定识别语言，空串时由 whisper 探测；识别结果（含缓存）经 asr 清理，循环处写入 Warnings；Notify 报告改走语音识别、命中缓存等阶段
