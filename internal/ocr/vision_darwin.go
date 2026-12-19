package ocr

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/no-today/grab/internal/cocoa"
)

// accurate 即 VNRequestTextRecognitionLevelAccurate；fast 只认拉丁文字。
const accurate = 0

var load = sync.OnceValue(func() error {
	return cocoa.Load(
		"/System/Library/Frameworks/Foundation.framework/Foundation",
		"/System/Library/Frameworks/Vision.framework/Vision",
	)
})

// Recognize 识别图片文件 path 中的文字，同步执行，可在任意 goroutine 调用。
func Recognize(path string, langs []string) ([]Line, error) {
	if err := load(); err != nil {
		return nil, fmt.Errorf("loading Vision: %w", err)
	}
	runtime.LockOSThread() // 自动释放池属于当前线程
	defer runtime.UnlockOSThread()
	sel, class, str := cocoa.Sel, cocoa.Class, cocoa.NSString
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))

	url := class("NSURL").Send(sel("fileURLWithPath:"), str(path))
	handler := class("VNImageRequestHandler").Send(sel("alloc")).
		Send(sel("initWithURL:options:"), url, class("NSDictionary").Send(sel("dictionary")))
	defer handler.Send(sel("release"))
	req := class("VNRecognizeTextRequest").Send(sel("alloc")).Send(sel("init"))
	defer req.Send(sel("release"))
	req.Send(sel("setRecognitionLevel:"), accurate)
	req.Send(sel("setUsesLanguageCorrection:"), true)
	ls := make([]objc.ID, len(langs))
	for i, l := range langs {
		ls[i] = str(l)
	}
	req.Send(sel("setRecognitionLanguages:"), cocoa.NSArray(ls...))

	var nsErr objc.ID
	if !objc.Send[bool](handler, sel("performRequests:error:"), cocoa.NSArray(req), unsafe.Pointer(&nsErr)) {
		return nil, fmt.Errorf("Vision: %s", cocoa.GoString(nsErr.Send(sel("localizedDescription"))))
	}
	results := req.Send(sel("results"))
	n := objc.Send[uint](results, sel("count"))
	out := make([]Line, 0, n)
	for i := range n {
		obs := results.Send(sel("objectAtIndex:"), i)
		cand := obs.Send(sel("topCandidates:"), uint(1)).Send(sel("firstObject"))
		if cand == 0 {
			continue
		}
		box := objc.Send[cocoa.Rect](obs, sel("boundingBox"))
		out = append(out, Line{
			Text:       cocoa.GoString(cand.Send(sel("string"))),
			Confidence: objc.Send[float32](cand, sel("confidence")),
			X:          box.Origin.X, Y: box.Origin.Y, W: box.Size.W, H: box.Size.H,
		})
	}
	return out, nil
}
