// screen 模块读出画面上的文字：幻灯片、表格与烧录字幕，补上口播没念出来的部分。
// 选帧（画面切换处，或均匀采样）→ ocr 识字 → 去掉台标水印、合并相邻重复 → 去掉与口播重复的文字，产出带时刻的文字轨。
// 由 cli 的 text --screen 调用；每帧识字结果缓存，清理规则调整后无需重新识别。
package screen

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"

	"github.com/no-today/grab/internal/frame"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/ocr"
	"github.com/no-today/grab/internal/subtitle"
)

const (
	// Size 是识字用帧的长边：1024 时中文小字多半认错，1280 起可靠。
	Size = 1600
	// maxFrames 限定一次识字的帧数（约 0.3 秒一帧）。
	maxFrames = 300
	// shortVideo 以内按每秒一帧采样：短视频的烧录字幕只占画面一角，画面切换检测不到它的变化。
	shortVideo = 3 * time.Minute
	// sampleLimit 以下的采样间隔顺序解码一遍，更长的间隔逐帧定位。
	sampleLimit = 10 * time.Second
	parallel    = 2
	minConf     = 0.5
	sameText    = 0.8 // 相邻帧文字相似度达到此值视为同一画面文字
	spokenText  = 0.6 // 一行屏幕文字有此比例的字出现在附近口播里，视为口播的字幕（识别各有出入，不求全同）
	speechSlack = 2 * time.Second
	// 采样间隔不超过 steadyEvery 时，一行字须在相邻帧的同一位置（中心各轴相差不超过 steadyShift）再现才保留：
	// 后期叠加的字不动（实测抖动约 0.006），实物上的字（球衣、招牌）随镜头移动或一闪而过。
	steadyEvery = 2 * time.Second
	steadyShift = 0.01
)

// Options 描述一次读取。
type Options struct {
	From, To time.Duration      // To 为 0 表示到结尾
	Duration time.Duration      // 视频总长；未知为 0
	Changes  []frame.Change     // 画面切换；为空或过密时改为均匀采样
	Speech   []subtitle.Segment // 口播文字，与之重复的屏幕文字被略去
	Dir      string             // 帧与识字缓存的目录
	Progress func(percent int)
}

// page 是一帧的识字结果，缓存在磁盘上。
type page struct {
	At    time.Duration `json:"at"`
	Lines []line        `json:"lines"` // 自上而下、自左而右
}

// line 是一行字与它的中心位置（归一化坐标）。
type line struct {
	Text string  `json:"text"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Read 读出 [From, To) 的画面文字，每条为一段画面停留期间的文字。
func Read(ctx context.Context, src *frame.Source, o Options) ([]subtitle.Segment, error) {
	to := cmp.Or(o.To, o.Duration)
	shots, every, err := pick(ctx, src, o, to)
	if err != nil {
		return nil, err
	}
	pages, err := recognize(ctx, shots, o)
	if err != nil {
		return nil, err
	}
	return clean(pages, every, to, o.Speech), nil
}

// pick 选帧：较长且画面切换稀疏（幻灯片、录屏）时取切换处；否则均匀采样。返回帧与采样间隔（取切换处时为 0）。
func pick(ctx context.Context, src *frame.Source, o Options, to time.Duration) ([]frame.Shot, time.Duration, error) {
	span := to - o.From
	if span > shortVideo && len(o.Changes) > 1 && !frame.Dense(o.Changes, span) {
		times := make([]time.Duration, len(o.Changes))
		for i, c := range o.Changes {
			times[i] = c.At
		}
		shots, err := src.Grab(ctx, times, Size, o.Dir)
		return shots, 0, err
	}
	if span <= 0 {
		return nil, 0, fmt.Errorf("the video's length is unknown; give --to")
	}
	every := max(time.Second, (span / maxFrames).Round(time.Second))
	if every < sampleLimit {
		shots, err := src.Sample(ctx, o.From, to, every, Size, o.Dir)
		return shots, every, err
	}
	var times []time.Duration
	for t := o.From; t < to; t += every {
		times = append(times, t)
	}
	shots, err := src.Grab(ctx, times, Size, o.Dir)
	return shots, every, err
}

// recognize 逐帧识字，结果按帧文件缓存在旁边的 .ocr.json。
func recognize(ctx context.Context, shots []frame.Shot, o Options) ([]page, error) {
	pages := make([]page, len(shots))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	var done int
	report := make(chan struct{})
	go func() {
		for range report {
			done++
			if o.Progress != nil {
				o.Progress(100 * done / len(shots))
			}
		}
	}()
	for i, s := range shots {
		g.Go(func() error {
			if gctx.Err() != nil {
				return gctx.Err()
			}
			p, err := recognizeOne(s)
			pages[i] = p
			report <- struct{}{}
			return err
		})
	}
	err := g.Wait()
	close(report)
	return pages, err
}

func recognizeOne(s frame.Shot) (page, error) {
	cache := s.Path + ".ocr.json"
	if raw, err := os.ReadFile(cache); err == nil {
		var p page
		if json.Unmarshal(raw, &p) == nil {
			p.At = s.At
			return p, nil
		}
	}
	lines, err := ocr.Recognize(s.Path, ocr.Langs)
	if err != nil {
		return page{}, err
	}
	slices.SortStableFunc(lines, func(a, b ocr.Line) int {
		return cmp.Or(cmp.Compare(b.Y+b.H, a.Y+a.H), cmp.Compare(a.X, b.X)) // Vision 原点在左下角
	})
	p := page{At: s.At}
	for _, l := range lines {
		if l.Confidence >= minConf && strings.TrimSpace(l.Text) != "" {
			p.Lines = append(p.Lines, line{Text: strings.TrimSpace(l.Text), X: l.X + l.W/2, Y: l.Y + l.H/2})
		}
	}
	if raw, err := json.Marshal(p); err == nil {
		_ = os.WriteFile(cache, raw, 0o644) // 缓存失败不影响本次结果
	}
	return p, nil
}

// clean 把逐帧文字整理成文字轨：口播念过的行、碎片与（密集采样时）不在原位停留的行略去；
// 一半以上的帧都有的行（标题、台标、水印）只在首次出现处列一次；其余相邻帧的相同文字合并。every 为 0 时一帧的文字持续到下一帧。
func clean(pages []page, every, to time.Duration, speech []subtitle.Segment) []subtitle.Segment {
	if every > 0 && every <= steadyEvery {
		pages = steady(pages)
	}
	ends := make([]time.Duration, len(pages))
	for i, p := range pages {
		ends[i] = p.At + every
		if every == 0 {
			ends[i] = to
			if i+1 < len(pages) {
				ends[i] = pages[i+1].At
			}
		}
	}
	held := persistent(pages)
	var out, fixed []subtitle.Segment
	fixedAt := map[string]int{}
	for i, p := range pages {
		var kept []string
		for _, ln := range p.Lines {
			l := ln.Text
			k := norm(l)
			if len([]rune(k)) < 2 || spoken(l, p.At, ends[i], speech) {
				continue
			}
			if held[k] {
				if at, ok := fixedAt[k]; ok {
					fixed[at].End = secs(ends[i])
				} else {
					fixedAt[k] = len(fixed)
					fixed = append(fixed, subtitle.Segment{Start: secs(p.At), End: secs(ends[i]), Text: l})
				}
				continue
			}
			kept = append(kept, l)
		}
		if len(kept) == 0 {
			continue
		}
		text := strings.Join(kept, " ")
		if n := len(out); n > 0 && out[n-1].End.D() >= p.At && similar(norm(out[n-1].Text), norm(text)) >= sameText {
			out[n-1].End = secs(ends[i])
			continue
		}
		out = append(out, subtitle.Segment{Start: secs(p.At), End: secs(ends[i]), Text: text})
	}
	if len(fixed) > 0 { // 常驻文字按首次出现的时刻并为一条
		texts := make([]string, len(fixed))
		start, end := fixed[0].Start, fixed[0].End
		for i, h := range fixed {
			texts[i] = h.Text
			start, end = min(start, h.Start), max(end, h.End)
		}
		out = append([]subtitle.Segment{{Start: start, End: end, Text: strings.Join(texts, " ")}}, out...)
	}
	slices.SortStableFunc(out, func(a, b subtitle.Segment) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

// steady 只留在相邻帧同一位置再现的行（叠加的标题、字幕、贴纸文字），去掉随镜头移动或一闪而过的实物文字。
func steady(pages []page) []page {
	out := make([]page, len(pages))
	for i, p := range pages {
		out[i] = page{At: p.At}
		for _, l := range p.Lines {
			if (i > 0 && stays(l, pages[i-1])) || (i+1 < len(pages) && stays(l, pages[i+1])) {
				out[i].Lines = append(out[i].Lines, l)
			}
		}
	}
	return out
}

// stays 判断 l 是否在帧 p 的同一位置以相近文字出现。
func stays(l line, p page) bool {
	for _, o := range p.Lines {
		if math.Abs(o.X-l.X) <= steadyShift && math.Abs(o.Y-l.Y) <= steadyShift && similar(norm(o.Text), norm(l.Text)) >= sameText {
			return true
		}
	}
	return false
}

// persistent 找出一半以上的帧都有的文字行：标题、台标、水印。帧数太少时不判定。
func persistent(pages []page) map[string]bool {
	out := map[string]bool{}
	if len(pages) < 4 {
		return out
	}
	count := map[string]int{}
	for _, p := range pages {
		seen := map[string]bool{}
		for _, l := range p.Lines {
			if k := norm(l.Text); k != "" && !seen[k] {
				seen[k] = true
				count[k]++
			}
		}
	}
	for k, n := range count {
		if 2*n > len(pages) {
			out[k] = true
		}
	}
	return out
}

// spoken 判断一行屏幕文字是否就是 [from, to) 附近口播的字幕：其词（汉字按两字一组）大多出现在附近的口播里。
func spoken(line string, from, to time.Duration, speech []subtitle.Segment) bool {
	var near strings.Builder
	for _, sp := range speech {
		if sp.End.D() >= from-speechSlack && sp.Start.D() <= to+speechSlack {
			near.WriteString(sp.Text)
		}
	}
	if near.Len() == 0 {
		return false
	}
	pool := map[string]int{}
	for _, u := range units(near.String()) {
		pool[u]++
	}
	text := units(line)
	hit := 0
	for _, u := range text {
		if pool[u] > 0 {
			pool[u]--
			hit++
		}
	}
	return len(text) > 0 && float64(hit)/float64(len(text)) >= spokenText
}

// units 把文字切成比较单位：拉丁文字按词（小写），汉字按相邻两字。
// 单字或字母放进几分钟的口播里几乎总能找到，按词与字对比较才不误判。
func units(s string) []string {
	var out []string
	var word []rune
	var han []rune
	flush := func() {
		if len(word) > 0 {
			out = append(out, strings.ToLower(string(word)))
			word = word[:0]
		}
		switch {
		case len(han) == 1:
			out = append(out, string(han))
		case len(han) > 1:
			for i := 0; i+1 < len(han); i++ {
				out = append(out, string(han[i:i+2]))
			}
		}
		han = han[:0]
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			if len(word) > 0 {
				flush()
			}
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if len(han) > 0 {
				flush()
			}
			word = append(word, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// norm 去掉空白、标点与符号并转小写，用于比较。
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// similar 是按编辑距离算的相似度（0–1）。
func similar(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 && len(rb) == 0 {
		return 1
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return 1 - float64(prev[len(rb)])/float64(max(len(ra), len(rb)))
}

func secs(d time.Duration) media.Seconds { return media.Seconds(d) }
