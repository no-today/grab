module: internal/media/
level: L2
parent: /CLAUDE.md
members:
  media.go: Media/Format/Kind/Protocol 模型；Formats、Images、Entries 三种形态共用一个 Media，IsList 判定纯列表；Via 为代为解析的后备工具名；PartialFormats 表示站点这次没给清晰度列表，由 cli 提示用户；File 非空表示本地文件；ImageSubtitles 是其中读不出文字的图片字幕；Seconds 为全仓时长类型，JSON 编码为秒（毫秒精度）；Format.Headers 覆盖 Media.Headers；Format.URL 与 Subtitle.URL 为空时不编码（info 默认去掉签名直链）；Chapter 为作者划分的章节（起点 + 标题）；Subtitle.Ext 记录源格式，Forced 为本地文件的只译外语标记，Auto 标记识别生成的轨
  errors.go: Error 与 Code 分类（unsupported、not_found、login_required、rate_limited、geo_blocked、site_changed、needs_runtime、network）
