module: internal/scrape/
level: L2
parent: /CLAUDE.md
members:
  json.go: Get/Str/Int/Float/List/Unix 沿路径取值，Unix 对缺失或 0 的时间戳返回零值，缺字段返回零值；Find 按键名递归定位层级易变的节点，顺序确定；JSONAfter 解码标记后的首个 JSON 值，抽取页面内嵌数据
  html.go: 正则读取 meta、title、开始标签与属性，不构建 DOM；Resolve 解析相对地址并排除 data:/blob:
