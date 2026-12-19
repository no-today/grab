// cli 模块的时刻解析：text 的 --from/--to 与 frame 的各时刻旗标共用。
// 接受 grab text 输出里的 [hh:mm:ss] 原样粘贴。
package cli

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func rangeFlags(cmd *cobra.Command, from, to *string) {
	cmd.Flags().StringVar(from, "from", "", helpText("开始时间，如 `1:30`", "Start at a time such as `1:30`"))
	cmd.Flags().StringVar(to, "to", "", helpText("结束时间，如 `3:00`，默认到片尾", "Stop at a time such as `3:00`, by default at the end"))
}

// timeRange 解析 --from 与 --to；to 为 0 表示到结尾。
func timeRange(from, to string) (time.Duration, time.Duration, error) {
	f, err := parseClock(from)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: --from: %v", errUsage, err)
	}
	t, err := parseClock(to)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: --to: %v", errUsage, err)
	}
	if to != "" && t <= f {
		return 0, 0, fmt.Errorf(helpText("%w: --to 必须晚于 --from", "%w: --to must be later than --from"), errUsage)
	}
	return f, t, nil
}

func invalidTime(s string) error {
	return fmt.Errorf(helpText("无法识别 %q，时间可以写成 90、1:30、1:02:03 或 [00:39:48]", "invalid time %q. Use 90, 1:30, 1:02:03 or [00:39:48]"), s)
}

// parseClock 读取 90、1:30、1:02:03、39:48.5、[00:39:48] 等写法；空串为 0。
func parseClock(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	s = strings.Trim(strings.TrimSpace(s), "[]")
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, invalidTime(s)
	}
	var secs float64
	for i, p := range parts {
		var n float64
		var err error
		if i == len(parts)-1 {
			n, err = strconv.ParseFloat(p, 64) // 只有秒位可带小数
		} else {
			var k int
			k, err = strconv.Atoi(p)
			n = float64(k)
		}
		if err != nil || n < 0 {
			return 0, invalidTime(s)
		}
		secs = secs*60 + n
	}
	if math.IsNaN(secs) || secs >= time.Duration(math.MaxInt64).Seconds() {
		return 0, invalidTime(s)
	}
	return time.Duration(secs*1000+0.5) * time.Millisecond, nil
}

// parseClocks 读取逗号分隔的多个时刻。
func parseClocks(s string) ([]time.Duration, error) {
	var out []time.Duration
	for _, p := range strings.Split(s, ",") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		t, err := parseClock(p)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// parseStep 读取间隔：5s、1m30s 这类时长，或与时刻相同的写法。
func parseStep(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d, nil
	}
	d, err := parseClock(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf(helpText("无法识别 %q，时间间隔可以写成 5s 或 1m", "invalid interval %q. Use 5s or 1m"), s)
	}
	return d, nil
}
