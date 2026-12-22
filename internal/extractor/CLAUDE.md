module: internal/extractor/
level: L2
parent: /CLAUDE.md
members:
  extractor.go: Extractor 接口（Name/Match/Extract）；Env 持有 HTTP、可选 JS、可选 Page、可选 Backup、Resolve 递归入口、Limit 列表条数上限；PageRunner 为浏览器层扩展点，由 internal/webkit 实现；Backup 为后备解析工具，由 internal/ytdlp 实现
  registry.go: NewRegistry 接收有序站点切片与兜底；Describe 为帮助页提供站点名，Find 按切片顺序匹配，未命中交给兜底；Extract 注入 Resolve 并以 ctx 深度上限 3 阻断嵌入环；最外层解析失败且 backupHelps 认为换工具有用时转给 Env.Backup，仍失败则保留原分类；Backup 供 cli 直接换用后备，已支持的站点沿用自己的站点名；ParseURL（还原 shell 转义的标点，拒绝不像网址的主机名，如「@karpathy」）、HostIs 为站点共用工具
  chapters.go: DescriptionChapters 从简介逐行读「0:00 标题」式章节；至少两条、从 0:00 起、严格递增且在时长内才算，供站点提取器共用
