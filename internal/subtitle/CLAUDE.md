module: internal/subtitle/
level: L2
parent: /CLAUDE.md
members:
  subtitle.go: Parse 把 vtt、srt、ass、bcc 解析为 Segment（起止为 media.Seconds），去标签与实体，滚动字幕逐行去重；SRT、Text 渲染；DropSounds 去掉只有声音标注（[Music]、*music*、♪）的片段；Quiet 找出不短于 QuietGap（20 秒）的无文字区间；Paragraphs 把相邻片段并成段落（满 20 秒遇句末标点断段，满 45 秒强制断段，停顿 5 秒断段；不写标点的中日韩字幕段内保留换行，Text 在段间空行）；Clock 格式化 hh:mm:ss
  ass.go: ASS/SSA 只取对白文字，按时间排序，舍去绘图、fx 与逐字定位的特效行，合并叠层重复的同文行；没有 Format 行时按 mkv 内嵌轨的字段顺序读
  decode.go: Decode 把字幕文件转成 UTF-8：先看 UTF-16 BOM 与 UTF-8，再按常用字占比在 GB18030、Big5、韩文、日文编码中选一种，都不像时报告失败
