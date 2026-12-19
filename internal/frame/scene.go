// frame 模块的画面切换检测：找出画面换了内容的时刻，供取帧对准幻灯片、表格，或在文字稿里提示「这里该看画面」。
// ffmpeg 以每秒一帧解出 64×36 灰度图，逐帧与「上一次切换时的画面」（锚点）比平均差值。
// 与相邻帧相比不同，渐变、缩放式过渡不会被摊薄而漏检。
package frame

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/no-today/grab/internal/download"
)

const (
	sceneW, sceneH = 64, 36
	// DefaultThreshold 适合幻灯片与录屏；实拍画面持续变化，需调高到 12 以上。
	DefaultThreshold = 8.0
	DefaultMinGap    = 10 * time.Second
	// ScanSize 是检测所用视频流的目标长边：只需看清构图，取最小的流以少传数据。
	ScanSize = 256
)

// Change 是一次画面切换。Score 为与锚点画面的平均灰度差（0–255），越大变化越明显；区间起点的 Score 为 0。
type Change struct {
	At    time.Duration
	Score float64
}

// SceneOptions 控制检测灵敏度。
type SceneOptions struct {
	Threshold float64 // 平均灰度差超过此值视为切换
	// MinGap 内再次变化不另记切换，而是把上一次切换的时刻后移到这次：过渡动画结束、画面稳定时取帧才清楚。
	MinGap time.Duration
	// Progress 报告扫描进度（0–100），区间长度未知时不调用。
	Progress func(percent int)
}

// Scenes 扫描 [from, to) 的画面切换，结果首项为区间起点。to 为 0 表示到结尾。
// 结果按参数缓存于 dir，重复扫描直接读取。
func (s *Source) Scenes(ctx context.Context, from, to time.Duration, o SceneOptions, dir string) ([]Change, error) {
	if to == 0 {
		to = s.Duration
	}
	cache := filepath.Join(dir, fmt.Sprintf("%s_scenes_%s_%s_%g_%s.json", download.Safe(s.Name), fileStamp(from), fileStamp(to), o.Threshold, o.MinGap))
	if raw, err := os.ReadFile(cache); err == nil {
		var out []Change
		if json.Unmarshal(raw, &out) == nil {
			return out, nil
		}
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if s.remote {
		args = append(args, "-rw_timeout", "30000000")
	}
	args = append(args, "-ss", seconds(from))
	if to > 0 {
		args = append(args, "-to", seconds(to))
	}
	args = append(args, "-i", s.input, "-an", "-sn",
		"-vf", fmt.Sprintf("fps=1,scale=%d:%d,format=gray", sceneW, sceneH), "-f", "rawvideo", "pipe:1")
	cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var total int
	if to > from {
		total = int((to - from) / time.Second)
	}
	out, err := detect(bufio.NewReader(stdout), from, o, total)
	if werr := cmd.Wait(); err == nil && werr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, s.upstream(fmt.Errorf("scanning for scene changes: ffmpeg: %w: %s", werr, stderr.String()))
	}
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no picture between %s and %s", Stamp(from), Stamp(to))
	}
	if raw, err := json.Marshal(out); err == nil && os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(cache, raw, 0o644) // 缓存失败不影响本次结果
	}
	return out, nil
}

// detect 读取每秒一帧的灰度图，与锚点比较。total 为预计帧数，用于报告进度。
func detect(r io.Reader, from time.Duration, o SceneOptions, total int) ([]Change, error) {
	const n = sceneW * sceneH
	var (
		out    []Change
		anchor = make([]byte, n)
		frame  = make([]byte, n)
		first  time.Duration // 最近一次切换首次被检出的时刻，MinGap 从这里算起
		step   = -1
	)
	for i := 0; ; i++ {
		if _, err := io.ReadFull(r, frame); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return out, nil
			}
			return out, err
		}
		at := from + time.Duration(i)*time.Second
		if o.Progress != nil && total > 0 && i*10/total > step {
			step = i * 10 / total
			o.Progress(min(100, step*10))
		}
		if i == 0 {
			copy(anchor, frame)
			out, first = append(out, Change{At: at}), at
			continue
		}
		score := meanDiff(anchor, frame)
		if score <= o.Threshold {
			continue
		}
		copy(anchor, frame)
		if prev := &out[len(out)-1]; at-first < o.MinGap {
			if prev.Score > 0 { // 区间起点不后移
				prev.At, prev.Score = at, max(prev.Score, score)
			}
			continue
		}
		out, first = append(out, Change{At: at, Score: score}), at
	}
}

// Dense 判断切换是否过密（不计起点，至少 5 次且平均每分钟超过 2 次）：多半是实拍画面，切换点不再对应内容。
func Dense(changes []Change, span time.Duration) bool {
	n := len(changes) - 1
	return span > 0 && n >= 5 && float64(n) > 2*span.Minutes()
}

func meanDiff(a, b []byte) float64 {
	var sum int
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(len(a))
}

// tail 保留 ffmpeg stderr 的最后一段，供报错。
type tail struct{ buf []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2048 {
		t.buf = t.buf[len(t.buf)-2048:]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.buf) }
