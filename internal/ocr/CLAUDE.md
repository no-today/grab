module: internal/ocr/
level: L2
parent: /CLAUDE.md
members:
  ocr.go: Line（文字、置信度、归一化框）与默认识别语言 Langs（简繁中文、英文）
  vision_darwin.go: Recognize 经 purego 同步调用 Vision 的 VNRecognizeTextRequest（精确模式，语言校正），在当前线程的自动释放池内执行，可在任意 goroutine 调用
  other.go: 非 macOS：Recognize 报 needs_runtime
