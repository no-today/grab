module: internal/download/
level: L2
parent: /CLAUDE.md
members:
  download.go: Downloader.Download 编排：图集逐张落盘；单流直接落盘；分离音视频先各自落盘再合流 MP4；临时文件以 .part 结尾，成功后改名；目标已存在即跳过，失败保留 .part 供下次续传，中断且有断点时错误标为 ErrPaused。File 取任意直链（同样续传）；SpeechWAV 转 16 kHz 单声道 WAV
  select.go: Select 把 Spec（best、ID、视频+音频、仅音频、画质）映射为 Plan；视频按 分辨率>帧率>直链>码率 排序，音频按 默认轨>非 DRC>AAC>码率 排序；同画质有合流流时优先单文件
  quality.go: Quality 是高、中、低三档或具体清晰度，兼作命令行旗标值，按该视频实有档位换算成短边上限；Heights 列出去重后的档位，供选流与命令行详情共用
  subtitles.go: PickSubtitles 按语言前缀挑轨，同语言人工轨优先；MissingLangs 报告无匹配的语言；落盘为「主干.语言[.auto].扩展名」，bcc 经 internal/subtitle 转 srt；FetchSubtitle 取原始正文；Embed 把字幕封装进 MP4 后删除外挂文件
  fetch.go: HTTPS 取流；bytes=0-0 探测 Range，支持时一律 10 MiB 分段并发写入同一文件，每段完成记入断点，20 秒无数据即重试该段，4xx 不重试
  resume.go: .part.resume 断点记录，以「站点/ID/格式」键与总长识别同一条流（签名 URL 每次变化），键或长度不符即从头下载
  ffmpeg.go: FFmpeg 边界，无损 merge、HLS/DASH remux 与字幕 embed，字幕以 mov_text 与 ISO 639-2 语言码封装，并为 SpeechWAV 执行音频转码，probe 探测本地文件；都经 runReporting 执行，按已输出时长报告百分比，时长未知时报告字节数；路径依次取 Downloader.FFmpeg、GRAB_FFMPEG、PATH；FFmpegPath 把同一查找规则给 frame 用
  local.go: Local 把本地音视频文件变成 Media（File 为路径），时长、流种类与内嵌文字字幕读自 ffmpeg 探测输出，旁边同名的 srt、vtt、ass 也算字幕（认简体、繁体、chs、tc 等标注，编码由 internal/subtitle 识别），图片字幕单列为 ImageSubtitles，forced 轨排在最后；内嵌轨先经 internal/matroska 凭索引取，取不全才由 ffmpeg 读完整个文件；FileID 按内容生成标识，改名后缓存仍有效；FetchSubtitle 遇本地文件时由此读取
  name.go: FileName 生成「标题 [ID]」主干，替换文件系统非法字符为全角形，连续空白折成一个空格，限 180 字节；Safe 将非法字符与控制字符替换为下划线，供缓存与取帧路径共用
