module: internal/archtest/
level: L2
parent: /CLAUDE.md
members:
  arch_test.go: TestGEB 校验每个包目录有 L2 且列全成员；TestLayers 按 layers 表校验内部依赖方向，站点包彼此零依赖且不直接导入 net/http，第三方模块只许出现在 thirdParty 表声明的包
