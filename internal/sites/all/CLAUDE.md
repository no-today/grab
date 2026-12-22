module: internal/sites/all/
level: L2
parent: internal/sites/CLAUDE.md
members:
  all.go: Registry() 是唯一列出全部站点的地方，切片顺序即路由顺序，generic 为兜底
  live_test.go: 站点健康巡检（构建标签 live，make health 运行），匿名解析真实样本并取一小段流；网络、地区、限流与缺运行时记为跳过，其余失败视为站点改版；不装后备工具，以免掩盖自研解析器失效，后备由 TestLiveBackup 单独巡检
