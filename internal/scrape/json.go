// scrape 模块的 JSON 容错访问层。
// 站点响应结构易变，提取器以路径取值而非绑定结构体，缺字段即零值。
package scrape

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Get 沿路径取值。路径元素为 string（对象键）或 int（数组下标，负数从尾部计）。
func Get(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			a, ok := v.([]any)
			if !ok {
				return nil
			}
			if k < 0 {
				k += len(a)
			}
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		default:
			return nil
		}
	}
	return v
}

// Find 深度优先收集树中所有键为 key 的值，不进入已命中的值内部。
// 对象键按字典序遍历，数组按下标，结果顺序确定。用于定位层级常变而键名稳定的节点。
func Find(v any, key string) []any {
	var out []any
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				if k == key {
					out = append(out, x[k])
				} else {
					walk(x[k])
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

// Str 取字符串；数字按十进制文本返回。
func Str(v any, path ...any) string {
	switch x := Get(v, path...).(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// Float 取数值；字符串形式的数字同样接受。
func Float(v any, path ...any) float64 {
	switch x := Get(v, path...).(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func Int(v any, path ...any) int64 { return int64(Float(v, path...)) }

// Unix 把路径上的秒级时间戳转为 time.Time；缺字段或为 0 时返回零值，以便 omitzero 省略。
func Unix(v any, path ...any) time.Time {
	if s := Int(v, path...); s > 0 {
		return time.Unix(s, 0)
	}
	return time.Time{}
}

// List 取数组；非数组返回 nil。
func List(v any, path ...any) []any {
	a, _ := Get(v, path...).([]any)
	return a
}

// Decode 把 JSON 文本解码为通用树。
func Decode(s string) (any, error) {
	var v any
	d := json.NewDecoder(strings.NewReader(s))
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// JSONAfter 在 s 中找到 marker，解码其后第一个完整 JSON 值（对象或数组）。
// 用于从 HTML 中抽取 `window.X = {...};` 或 `<script id="..">{...}</script>` 形式的内嵌数据。
func JSONAfter(s, marker string) (any, bool) {
	i := strings.Index(s, marker)
	if i < 0 {
		return nil, false
	}
	rest := s[i+len(marker):]
	j := strings.IndexAny(rest, "{[")
	if j < 0 {
		return nil, false
	}
	var v any
	d := json.NewDecoder(bytes.NewReader([]byte(rest[j:])))
	if err := d.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}
