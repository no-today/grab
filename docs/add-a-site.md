# 新增一个站点

## 要做的事

以新增站点 `example` 为例：

1. **新建包** `internal/sites/example/`，实现 `Extractor` 的三个方法：
   - `Name()` 返回站点名，如 `"Example"`，用于输出和缓存目录。
   - `Match(u)` 只看 URL 判断是不是自己的链接，不发网络请求。
   - `Extract(ctx, env, u)` 请求站点，返回 `Media`；失败时返回带 Code 的错误。
2. **导出**：包里写 `var Extractor extractor.Extractor = example{}`。
3. **接入**：在 `internal/sites/all/all.go` 的 `Registry()` 切片里加一项 `example.Extractor`。这是唯一列出全部站点的地方，切片顺序就是路由顺序。
4. **路由测试**：在 `internal/sites/all/routing_test.go` 加几条 URL，确认能被认领。
5. **巡检样本**：在 `internal/sites/all/live_test.go` 加一条长期公开的链接，运行 `make health` 确认能解析、能取流。
6. **文档**：
   - 写 `internal/sites/example/CLAUDE.md`，每个源文件一行，说明它的职责。`TestGEB` 检查每个包目录都有这个文件，且列全了目录里的文件。
   - 写 `docs/sites/example.md` 说明取数方案，结构照抄现有站点文档。

```mermaid
flowchart LR
  main["cmd/grab"] -- "all.Registry()" --> all["sites/all<br/>有序站点清单"]
  all -- 列入 --> pkg["sites/example<br/>var Extractor"]
  all -- 交给 --> reg["注册表"]
  reg -- "Match 认领后调用 Extract" --> pkg
```

## 可以用的工具

`Extract` 收到的 `env` 里有：

- `env.HTTP`：发请求。Cookie、代理、重试都已处理好。
- `env.Resolve(url)`：遇到短链或嵌入其他站点的播放器时，把新链接交回注册表。
- `env.JS`：需要执行站点 JS 时用；可能为空，为空时返回 `needs_runtime`。
- `env.Page`：数据只给真实浏览器页面时用，在页面里执行脚本；只有 macOS 上非空，为空时返回 `needs_runtime`。

常用辅助：

- `extractor.HostIs(u, "example.com")` 判断域名，子域也算。
- `scrape.Str(data, "a", "b", 0)` 按路径从 JSON 取值，字段缺失返回空值而不是报错。站点返回的 JSON 结构经常变，这比定义结构体更耐用。

## 不能做的事

- 不能导入其他站点的包。
- 不能导入 `download`。下载是产出层的事，站点只负责返回 `Media`。
- 不能直接导入 `net/http` 发请求，要用 `env.HTTP`，否则拿不到共享 Cookie、代理和重试。

这三条由 `TestLayers` 检查，违反即测试失败。

## 参考

可参考 `internal/sites/tiktok/tiktok.go`：读页面内嵌的 JSON，转成 `Media`。同目录的 `waf.go` 是 TikTok 特有的反爬处理，初读可以跳过。
