// ocr 模块的屏幕文字识别边界：输入一张图片，输出其中的文字行。
// 实现调用 macOS 的 Vision 框架（不需要 cgo）；其他系统报 needs_runtime。由 screen 对抽出的帧调用。
package ocr

// Line 是识别出的一行文字。Box 为归一化坐标（0–1，原点在左下角）。
type Line struct {
	Text       string
	Confidence float32
	X, Y, W, H float64
}

// Langs 是默认的识别语言，按优先级：简体、繁体中文与英文。Vision 的精确模式才支持中文。
var Langs = []string{"zh-Hans", "zh-Hant", "en-US"}
