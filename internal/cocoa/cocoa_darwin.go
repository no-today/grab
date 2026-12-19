package cocoa

import (
	"structs"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Load 以 RTLD_GLOBAL 载入框架二进制，如 /System/Library/Frameworks/Vision.framework/Vision。
func Load(frameworks ...string) error {
	for _, f := range frameworks {
		if _, err := purego.Dlopen(f, purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			return err
		}
	}
	return nil
}

// Sel 注册并返回选择子。
var Sel = objc.RegisterName

// Class 返回类对象，可直接 Send 类方法。
func Class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

// NSString 由 Go 字符串构造 autoreleased 的 NSString。
func NSString(s string) objc.ID {
	return Class("NSString").Send(Sel("stringWithUTF8String:"), s)
}

// GoString 读出 NSString 的内容；nil 返回空串。
func GoString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := objc.Send[*byte](id, Sel("UTF8String"))
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// NSArray 由对象构造 autoreleased 的 NSArray。
func NSArray(items ...objc.ID) objc.ID {
	a := Class("NSMutableArray").Send(Sel("array"))
	for _, it := range items {
		a.Send(Sel("addObject:"), it)
	}
	return a
}

// Size、Point、Rect 对应 CGSize、CGPoint、CGRect（64 位下即 NSSize 等）的内存布局。
type (
	Size struct {
		_    structs.HostLayout
		W, H float64
	}
	Point struct {
		_    structs.HostLayout
		X, Y float64
	}
	Rect struct {
		_      structs.HostLayout
		Origin Point
		Size   Size
	}
)
