module: internal/sites/youtube/ejs/
level: L2
parent: internal/sites/youtube/CLAUDE.md
members:
  ejs.go: go:embed 两个 JS 文件，Script 拼装 lib + require 垫片 + core + 输入 JSON
  lib.min.js: meriyah 解析器与 astring 生成器打包
  core.min.js: 在播放器 AST 中定位 n 与 sig 变换函数并执行
  LICENSE: Unlicense
