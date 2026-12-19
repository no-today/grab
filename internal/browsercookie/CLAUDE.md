module: internal/browsercookie/
level: L2
parent: /CLAUDE.md
members:
  browsercookie.go: Load 解析「浏览器[:配置名]」；Choices 列出已装浏览器与配置供补全，不触碰钥匙串；浏览器表给出 macOS 数据目录与钥匙串条目；Chrome、Edge、Brave、Arc、Chromium；非 macOS 报错并指向 --cookies
  chromium.go: 配置名缺省取 Local State 的 last_used，profiles 以 info_cache 给出「名称 · 账号」；复制 Cookies 库避开浏览器锁，经 /usr/bin/sqlite3 导出 JSON；钥匙串密码经 PBKDF2 派生 AES 密钥，解密 v10 值，库版本 ≥24 剥离 32 字节域名哈希
