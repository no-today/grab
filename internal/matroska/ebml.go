// EBML 元素的读取：mkv 的每个元素都是「ID、长度、内容」。输入可能损坏，越界一律视为没有。
package matroska

import "math/bits"

// element 是一个元素的头部；header 为 ID 与长度字段的字节数，size 为内容长度。
type element struct {
	id           int64
	header, size int
}

func (e element) end() int { return e.header + e.size }

// body 取内容，b 从元素头部开始。
func (e element) body(b []byte) []byte { return b[e.header:e.end()] }

// parse 读 b 开头的元素头部。
func parse(b []byte) (element, bool) {
	id, n, ok := vint(b, true)
	if !ok {
		return element{}, false
	}
	size, m, ok := vint(b[n:], false)
	if !ok {
		return element{}, false
	}
	return element{id: id, header: n + m, size: int(size)}, true
}

// vint 读变长整数：首字节前导零的个数决定总长。元素 ID 保留长度标记位，其余去掉。
func vint(b []byte, marker bool) (v int64, n int, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n = bits.LeadingZeros8(b[0]) + 1
	if len(b) < n {
		return 0, 0, false
	}
	v = int64(b[0])
	if !marker {
		v &= 1<<(8-n) - 1
	}
	for _, c := range b[1:n] {
		v = v<<8 | int64(c)
	}
	return v, n, true
}

// each 依次给出 b 中的子元素。
func each(b []byte, do func(id int64, body []byte)) {
	for len(b) > 0 {
		e, ok := parse(b)
		if !ok || e.size > len(b)-e.header {
			return
		}
		do(e.id, e.body(b))
		b = b[e.end():]
	}
}

// child 取第一个指定 ID 的子元素内容，没有为 nil。
func child(b []byte, want int64) (out []byte) {
	each(b, func(id int64, body []byte) {
		if id == want && out == nil {
			out = body
		}
	})
	return out
}

// number 把内容读作大端无符号整数。
func number(b []byte) int64 {
	var v int64
	for _, c := range b {
		v = v<<8 | int64(c)
	}
	return v
}
