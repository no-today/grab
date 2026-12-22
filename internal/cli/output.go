// cli 模块的终端渲染层。
// 视频摘要与列表输出到 stdout；进度条输出到 stderr，并发回调下以互斥锁串行化。
package cli

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

const redrawEvery = 150 * time.Millisecond

func printInfo(w io.Writer, m *media.Media) {
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(w, helpText("%s　%s\n", "%-10s %s\n"), k, v)
		}
	}
	row(helpText("标题", "Title"), m.Title)
	row(helpText("作者", "Author"), m.Author)
	row(helpText("平台", "Site"), m.Site)
	row(helpText("解析", "Via"), m.Via)
	if m.Duration > 0 {
		row(helpText("时长", "Duration"), subtitle.Clock(m.Duration.D()))
	}
	if !m.Published.IsZero() {
		row(helpText("发布", "Published"), m.Published.Format(time.DateOnly))
	}
	quality := qualities(m.Formats)
	if m.PartialFormats {
		quality += helpText("（这次没给出全部画质，可稍后重试）", " (not all levels were offered this time, retry later)")
	}
	row(helpText("画质", "Quality"), quality)
	printFormats(w, m.Formats)
	if len(m.Images) > 0 {
		row(helpText("图片", "Images"), fmt.Sprint(len(m.Images)))
	}
	if len(m.Entries) > 0 {
		row(helpText("条目", "Entries"), fmt.Sprint(len(m.Entries)))
	}
	if len(m.Subtitles) > 0 {
		if m.File == "" {
			row(helpText("字幕", "Subtitles"), subtitleLangs(m))
		} else {
			row(helpText("字幕", "Subtitles"), fmt.Sprint(len(m.Subtitles)))
			printTracks(w, m.Subtitles)
		}
	}
	if n := len(m.ImageSubtitles); n > 0 {
		row(helpText("图片字幕", "Image subs"), helpText(fmt.Sprintf("%d（读不出文字）", n), fmt.Sprintf("%d (cannot be read as text)", n)))
		for _, s := range m.ImageSubtitles {
			fmt.Fprintf(w, "  -  %s  %s\n", cmp.Or(s.Lang, "?"), s.Name)
		}
	}
	if len(m.Chapters) > 0 {
		row(helpText("章节", "Chapters"), fmt.Sprint(len(m.Chapters)))
		for _, c := range m.Chapters {
			fmt.Fprintf(w, "  [%s] %s\n", subtitle.Clock(c.Start.D()), c.Title)
		}
	}
	if m.IsList() {
		fmt.Fprintln(w)
		printEntries(w, m)
	}
}

// printTracks 逐条列出本地文件的字幕，序号与 text --track 对应。旁边的字幕文件显示文件名。
func printTracks(w io.Writer, subs []media.Subtitle) {
	for i, s := range subs {
		name := s.Name
		if !download.Embedded(s) {
			name = filepath.Base(s.URL)
		}
		fmt.Fprintf(w, "  %d  %s  %s\n", i+1, cmp.Or(s.Lang, "?"), name)
	}
}

// printEntries 以「序号  标题  链接」列出条目，序号从 1 起，与 --limit 对应。
func printEntries(w io.Writer, m *media.Media) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for i, e := range m.Entries {
		fmt.Fprintf(tw, "%d\t%s\t%s\n", i+1, e.Title, e.URL)
	}
	tw.Flush()
}

// subtitleLangs 列出字幕语言，自动生成的轨带 (auto) 标记。
func subtitleLangs(m *media.Media) string {
	if len(m.Subtitles) == 0 {
		return helpText("无", "none")
	}
	langs := make([]string, len(m.Subtitles))
	for i, s := range m.Subtitles {
		langs[i] = s.Lang
		if s.Auto {
			langs[i] += helpText("（自动）", "(auto)")
		}
	}
	return strings.Join(langs, " ")
}

// 同一画质常有多种编码。只显示可选档位，完整格式留在 info --json 中。
func qualities(formats []media.Format) string {
	var labels []string
	for _, h := range download.Heights(formats) {
		labels = append(labels, fmt.Sprintf("%dp", h))
	}
	return strings.Join(labels, helpText("、", ", "))
}

// maxFormatRows 以内才逐条列出格式；格式很多的站点只显示画质摘要。
const maxFormatRows = 8

// printFormats 逐条列出「ID 分辨率 帧率 码率 编码」，ID 可直接用于 -f。
// 只在有 2 条以上且带分辨率的格式时显示。
func printFormats(w io.Writer, formats []media.Format) {
	if len(formats) < 2 || len(formats) > maxFormatRows {
		return
	}
	known := false
	for _, f := range formats {
		known = known || f.Height > 0
	}
	if !known {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range formats {
		res := ""
		if f.Height > 0 {
			res = fmt.Sprintf("%dx%d", f.Width, f.Height)
		}
		fps := ""
		if f.FPS > 0 {
			fps = fmt.Sprintf("%gfps", f.FPS)
		}
		rate := ""
		if f.Bitrate > 0 {
			rate = fmt.Sprintf("%.1fMbps", float64(f.Bitrate)/1e6)
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", f.ID, res, fps, rate, strings.Join(nonEmpty(f.VCodec, f.ACodec), "+"))
	}
	tw.Flush()
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func humanBytes(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1<<20:
		return fmt.Sprintf("%.0fKiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1fMiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2fGiB", float64(n)/(1<<30))
}

// progress 报告进度，只写 stderr，有无 --json 都一样，stdout 因此始终只有结果。
// 终端下单行刷新；管道与 AI 调用下逐行输出阶段开始、完成与长阶段的每 10% 一行，
// 让调用方分得清「卡住」与「在干活」。下载器的分段 goroutine 并发调用 update。
type progress struct {
	mu      sync.Mutex
	w       io.Writer
	enabled bool   // stderr 是终端：单行刷新
	drawn   bool   // 终端上留有进度行，输出别的内容前要清掉
	item    string // 批量处理时的序号，如 "[2/10] "
	title   string
	last    time.Time
	stage   string
	began   time.Time
	base    int64 // 本阶段首次报告时已有的字节数；续传的部分不计入速度
	step    int   // 非终端下本阶段已输出到第几个 10%
}

func newProgress(w io.Writer) *progress {
	return &progress{w: w, enabled: interactive(w)}
}

func interactive(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// warn 输出一行警告；终端下先清掉进度行。
func (p *progress) warn(format string, args ...any) {
	p.line(helpText("警告：", "warning: ")+format, args...)
}

// note 输出一行阶段说明，如改走语音识别。
func (p *progress) note(format string, args ...any) {
	p.line("%s%s · %s", p.item, truncate(p.title, 40), fmt.Sprintf(format, args...))
}

// via 说明 m 由后备工具解析，m 为 nil 或来自自研解析器时不输出。
func (p *progress) via(m *media.Media) {
	if m != nil && m.Via != "" {
		p.note(helpText("改用 %s 解析", "resolved with %s"), m.Via)
	}
}

func (p *progress) line(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clear()
	fmt.Fprintf(p.w, format+"\n", args...)
}

// clear 清掉终端上的进度行；调用方持锁。
func (p *progress) clear() {
	if p.drawn {
		fmt.Fprint(p.w, "\r\033[K")
		p.drawn = false
	}
}

// enter 在阶段切换时重置计时；调用方持锁。返回是否为新阶段。
func (p *progress) enter(stage string, now time.Time) bool {
	if stage == p.stage {
		return false
	}
	p.stage, p.began, p.step, p.last = stage, now, -1, time.Time{}
	return true
}

// percent 报告以百分比计的阶段进度，如语音识别，附剩余时间估计。
func (p *progress) percent(stage string, pct int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.enter(stage, now)
	detail := fmt.Sprintf("%3d%%", pct)
	detail += timeLeft(now.Sub(p.began), int64(pct), int64(100-pct))
	p.emit(detail, pct, true)
}

func (p *progress) update(e download.Event) {
	if e.Percent {
		p.percent(e.Stage, int(e.Done))
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	fresh := p.enter(e.Stage, now)
	if fresh {
		p.base = e.Done
	}
	if p.enabled && !fresh && now.Sub(p.last) < redrawEvery && (e.Total == 0 || e.Done < e.Total) {
		return
	}
	detail, pct := "", 0
	if e.Total > 0 {
		pct = int(100 * e.Done / e.Total)
		detail = fmt.Sprintf("%5.1f%% of %s", 100*float64(e.Done)/float64(e.Total), humanBytes(e.Total))
	} else if e.Done > 0 {
		detail = humanBytes(e.Done)
	}
	if secs, got := now.Sub(p.began).Seconds(), e.Done-p.base; secs > 0.5 && got > 0 {
		detail += fmt.Sprintf(" · %s/s", humanBytes(int64(float64(got)/secs)))
		detail += timeLeft(now.Sub(p.began), got, e.Total-e.Done)
	}
	p.emit(detail, pct, e.Total > 0)
}

// timeLeft 按 elapsed 内完成 done 的速度估计做完 remain 还要多久；刚开始 5 秒内不准，不显示。
func timeLeft(elapsed time.Duration, done, remain int64) string {
	if done <= 0 || remain <= 0 || elapsed < 5*time.Second {
		return ""
	}
	left := time.Duration(float64(elapsed) * float64(remain) / float64(done))
	return " · about " + left.Round(time.Second).String() + " left"
}

// emit 输出一条进度；调用方持锁。终端下覆盖当前行，否则只在新阶段或跨过 10% 时另起一行。
// measured 表示 pct 有意义，终端下据此画进度条。
func (p *progress) emit(detail string, pct int, measured bool) {
	p.last = time.Now()
	if p.enabled {
		line := p.item + p.stage
		if measured {
			line += " " + gauge(pct)
		}
		if detail != "" {
			line += " " + detail
		}
		// 折行后 \r 只能回到最后一行，每次刷新都会多留一行。所以绘制时关闭自动折行，
		// 超宽部分由终端截掉；标题放在最后，被截的只会是它。
		fmt.Fprintf(p.w, "\r\033[K\033[?7l%s · %s\033[?7h", line, truncate(p.title, 40))
		p.drawn = true
		return
	}
	// 阶段开始与完成各一行；中间每 10% 一行，只给跑过 3 秒的阶段，免得小文件刷屏。
	started := p.step >= 0
	if pct/10 <= p.step || started && pct < 100 && time.Since(p.began) < 3*time.Second {
		return
	}
	p.step = pct / 10
	line := p.item + truncate(p.title, 40) + " · " + p.stage
	if detail != "" {
		line += " " + detail
	}
	fmt.Fprintln(p.w, line)
}

// gauge 画出 pct% 的进度条。
func gauge(pct int) string {
	const width = 24
	n := min(max(pct, 0), 100) * width / 100
	return strings.Repeat("█", n) + strings.Repeat("░", width-n)
}

// resolving 在解析第 n 条链接（共 total 条）期间占住进度行，免得终端上几秒没有动静。
// 非终端下不输出：解析很快，多一行没有信息。
func (p *progress) resolving(arg string, n, total int) {
	p.start(arg)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.item = ""
	if total > 1 {
		p.item = fmt.Sprintf("[%d/%d] ", n, total)
	}
	if p.enabled {
		p.stage = helpText("正在解析", "resolving")
		p.emit("", 0, false)
	}
}

func (p *progress) start(title string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.title, p.stage, p.began = title, "", time.Now()
}

// finish 清掉进度行。向 stdout 写结果前调用，免得两者在终端上挤在同一行；可重复调用。
func (p *progress) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clear()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
