// syndication 接口的 token 生成。
// 照搬 X 官方嵌入组件的算法：(id / 1e15 * π) 按 JavaScript Number.toString(36) 输出后去掉 0 与小数点。
package x

import (
	"math"
	"strconv"
	"strings"
)

const digits36 = "0123456789abcdefghijklmnopqrstuvwxyz"

func token(id string) string {
	n, err := strconv.ParseFloat(id, 64)
	if err != nil {
		return ""
	}
	s := jsBase36(n / 1e15 * math.Pi)
	return strings.NewReplacer("0", "", ".", "").Replace(s)
}

// jsBase36 复刻 V8 的 DoubleToRadixCString（radix 36）：小数位写到双精度可区分为止，末位按偶数舍入并进位。
// 只处理正数、整数部分小于 2^53 的输入，token 的取值范围恒在其中。
func jsBase36(v float64) string {
	const radix = 36
	integer := math.Floor(v)
	fraction := v - integer
	delta := math.Max(0.5*(math.Nextafter(v, math.Inf(1))-v), math.SmallestNonzeroFloat64)
	var frac []byte
	if fraction >= delta {
		for {
			fraction *= radix
			delta *= radix
			d := int(fraction)
			frac = append(frac, digits36[d])
			fraction -= float64(d)
			if fraction > 0.5 || (fraction == 0.5 && d&1 == 1) {
				if fraction+delta > 1 {
					frac, integer = roundUp(frac, integer)
					break
				}
			}
			if fraction < delta {
				break
			}
		}
	}
	out := strconv.FormatInt(int64(integer), radix)
	if len(frac) > 0 {
		out += "." + string(frac)
	}
	return out
}

// roundUp 给小数末位加一，逐位进位；全部进位时整数部分加一。
func roundUp(frac []byte, integer float64) ([]byte, float64) {
	for i := len(frac) - 1; i >= 0; i-- {
		d := strings.IndexByte(digits36, frac[i])
		if d+1 < 36 {
			frac[i] = digits36[d+1]
			return frac[:i+1], integer
		}
	}
	return frac[:0], integer + 1
}
