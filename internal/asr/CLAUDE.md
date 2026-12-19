module: internal/asr/
level: L2
parent: /CLAUDE.md
members:
  asr.go: Transcriber 接口与 whisper.cpp 实现；FindWhisper 定位 whisper-cli（GRAB_WHISPER、GRAB_WHISPER_MODEL 覆盖）；未指定语言时先 -dl 探测（只看开头 30 秒），中文追加简体提示词，再 -oj 转写并从 stderr 读进度；Model 给出默认模型文件名与下载地址
  clean.go: 识别结果清理；Collapse 把片段内重复单元与连续相同片段压回一次并返回修复位置，FullWidth 把紧邻汉字（可隔空格）的半角标点换成全角
