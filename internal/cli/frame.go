// cli 模块的 frame 子命令。
// 打开视频前校验参数，默认生成概览图，也可按时刻、间隔或画面切换截图。
// 来源依次取：本地文件参数 → 已下载的同 ID 文件 → 远程视频流（只取所需片段）。
package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/frame"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

const (
	defaultFrameSize = 1024
	maxFrames        = 30
	aroundSpan       = 3 * time.Second
)

type frameOptions struct {
	at, around, from, to, every, grid string
	size                              int
	dir                               string
	scenes                            bool
}

func frameExamples() string {
	return helpText(`  grab frame "链接"                全片概览
  grab frame "链接" --at 1:30      截取第 1 分 30 秒
  grab frame ./video.mp4           也可以用本地文件`,
		`  grab frame "URL"            Preview the whole video
  grab frame "URL" --at 1:30  Take one frame at 1 minute 30 seconds
  grab frame ./video.mp4      Use a local video`)
}

func newFrame(g *globals, stdout, stderr io.Writer) *cobra.Command {
	var o frameOptions
	cmd := &cobra.Command{
		Use:               helpText("frame 链接或文件", "frame URL_OR_FILE"),
		Short:             helpText("默认拼成一张 4×3 概览图，输出图片路径。", "Print the image path. The default preview is a 4×3 grid."),
		Example:           frameExamples(),
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeInput,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, name := range []string{"at", "around", "from", "to", "every", "grid"} {
				if f := cmd.Flags().Lookup(name); f.Changed && strings.TrimSpace(f.Value.String()) == "" {
					return fmt.Errorf(helpText("%w: --%s 需要填写值", "%w: --%s requires a value"), errUsage, name)
				}
			}
			return runFrame(cmd.Context(), g, o, oneURL(args), stdout, stderr)
		},
	}
	fs := cmd.Flags()
	fs.StringVar(&o.at, "at", "", helpText("截取指定时刻，如 `1:30`，最多 30 个时刻，用逗号分隔", "Take a frame at `1:30` or up to 30 times separated by commas"))
	fs.StringVar(&o.around, "around", "", helpText("截取 `1:30` 前后各 3 秒，每秒一张", "Take one frame per second within 3 seconds of `1:30`"))
	rangeFlags(cmd, &o.from, &o.to)
	fs.StringVar(&o.every, "every", "", helpText("按间隔截图，如 `5s` 或 1m，最多 30 张", "Take a frame every `5s` or 1m, up to 30 frames"))
	fs.StringVar(&o.grid, "grid", "", helpText("把截图拼成一张图，如 `3x2` 表示 3 列 2 行，行列各 1 到 10", "Combine frames in one image, e.g. `3x2` for 3 columns and 2 rows (1–10 each)"))
	fs.BoolVar(&o.scenes, "scenes", false, helpText("按画面切换截图，适合幻灯片", "Take frames at scene changes, useful for slides"))
	fs.IntVar(&o.size, "size", defaultFrameSize, helpText("图片长边的像素数，如 `2048`", "Set the longer edge in pixels, e.g. `2048`"))
	fs.StringVarP(&o.dir, "output", "o", "", helpText("保存到指定目录，如 `./shots`，默认放在缓存中", "Save to a folder such as `./shots` instead of the cache"))
	cmd.RegisterFlagCompletionFunc("output", completeDirs)
	return cmd
}

// shotRecord 是 --json 下一张帧的记录。
type shotRecord struct {
	At    string  `json:"at"`   // hh:mm:ss[.mmm]
	Time  float64 `json:"time"` // 秒
	Path  string  `json:"path"`
	W     int     `json:"w"`
	H     int     `json:"h"`
	Score float64 `json:"score,omitempty"` // --scenes：与上一画面的平均灰度差（0–255）
}

// gridRecord 是 --json 下拼板的记录；cells 按从左到右、从上到下的顺序。
type gridRecord struct {
	Path  string       `json:"path"`
	W     int          `json:"w"`
	H     int          `json:"h"`
	Cols  int          `json:"cols"`
	Rows  int          `json:"rows"`
	Cells []cellRecord `json:"cells"`
}

type cellRecord struct {
	At   string  `json:"at"`
	Time float64 `json:"time"`
}

func runFrame(ctx context.Context, g *globals, o frameOptions, arg string, stdout, stderr io.Writer) error {
	plan, err := o.plan()
	if err != nil {
		return err
	}
	if o.size < 64 {
		return fmt.Errorf(helpText("%w: --size 至少为 64 像素", "%w: --size must be at least 64 pixels"), errUsage)
	}
	bar := g.progress(stderr)
	defer bar.finish()
	v, err := resolveVideo(ctx, g, arg, o.dir, bar)
	if err != nil {
		return err
	}
	if v.file != "" {
		return takeFrames(ctx, g, o, plan, v, bar, stdout)
	}
	_, err = withRenewal(ctx, g.reg, v.env, arg, v.m, bar, func(m *media.Media) (struct{}, error) {
		v, err := videoOf(v.env.HTTP, m, o.dir, bar)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, takeFrames(ctx, g, o, plan, v, bar, stdout)
	})
	return err
}

// takeFrames 从 v 取帧并输出结果；全部取到后才写 stdout，失败可整体重来，已有的帧直接复用。
func takeFrames(ctx context.Context, g *globals, o frameOptions, plan framePlan, v *video, bar *progress, stdout io.Writer) error {
	cols, rows := plan.cols, plan.rows
	cell := cellSize(o.size, cols, rows)
	src, err := v.open(ctx, cell)
	if err != nil {
		return err
	}
	defer src.Close()
	if src.Duration == 0 && len(plan.at) == 0 && plan.to == 0 {
		src.ProbeDuration(ctx)
	}
	var (
		times  []time.Duration
		scores map[time.Duration]float64
	)
	if o.scenes {
		times, scores, err = plan.sceneTimes(ctx, v, src, bar)
	} else {
		times, err = plan.times(src.Duration)
	}
	if err != nil {
		return err
	}
	dir := v.dir
	bar.note("taking %d frame(s)", len(times))
	shots, err := src.Grab(ctx, times, cell, dir)
	if err != nil {
		if v.file == "" {
			return fmt.Errorf(helpText(`无法从链接截图，可先下载再运行 grab frame "文件路径"。%w`, `Could not take frames from the link. Download the video and run grab frame "FILE". %w`), err)
		}
		return err
	}
	bar.finish()
	if cols == 0 {
		for _, s := range shots {
			if g.json {
				r := record(s)
				r.Score = scores[s.At]
				printJSONLine(stdout, r)
			} else {
				fmt.Fprintln(stdout, s.Path)
			}
		}
		return nil
	}
	rows = (len(shots) + cols - 1) / cols
	kind := "grid"
	if o.scenes {
		kind = "scenes"
	}
	name := fmt.Sprintf("%s_%s_%s_%s_%dx%d_%d.jpg", download.Safe(src.Name), kind,
		fileClock(times[0]), fileClock(times[len(times)-1]), cols, rows, o.size)
	path := filepath.Join(dir, name)
	w, h, err := frame.Grid(shots, cols, path)
	if err != nil {
		return err
	}
	if !g.json {
		fmt.Fprintln(stdout, path)
		return nil
	}
	rec := gridRecord{Path: path, W: w, H: h, Cols: cols, Rows: rows}
	for _, s := range shots {
		rec.Cells = append(rec.Cells, cellRecord{At: frame.Stamp(s.At), Time: s.At.Seconds()})
	}
	printJSONLine(stdout, rec)
	return nil
}

// cellSize 是每帧的长边：单帧即 size；拼板时按行列中较多的一边均分，使整板长边不超过 size。
func cellSize(size, cols, rows int) int {
	if cols == 0 {
		return size
	}
	n := max(cols, rows)
	return max(120, (size-(n-1)*frame.CellGap)/n)
}

func record(s frame.Shot) shotRecord {
	return shotRecord{At: frame.Stamp(s.At), Time: s.At.Seconds(), Path: s.Path, W: s.W, H: s.H}
}

// video 是取帧的对象：本地文件，或一条 Media（已下载时用本地文件）。
type video struct {
	file string // 本地文件；为空时取 m 的远程流
	m    *media.Media
	http *httpx.Client
	env  extractor.Env // 重新解析链接用；仅由链接参数打开时有值
	dir  string        // 成品与检测结果的目录
}

// resolveVideo 按 本地文件参数 → 已下载文件 → 远程流 的顺序确定取帧对象。
func resolveVideo(ctx context.Context, g *globals, arg, dir string, bar *progress) (*video, error) {
	if ok, err := localFile(arg); err != nil {
		return nil, err
	} else if ok {
		bar.start(filepath.Base(arg))
		id, err := download.FileID(arg)
		if err != nil {
			return nil, err
		}
		return localVideo(arg, id, dir)
	}
	bar.resolving(arg, 1, 1)
	env, err := g.env(ctx)
	if err != nil {
		return nil, err
	}
	m, err := g.reg.Extract(ctx, env, arg)
	if err != nil {
		return nil, err
	}
	if m.IsList() {
		return nil, fmt.Errorf(helpText("%w: 这是播放列表，请选择其中一个视频截图", "%w: select one video from this playlist to take frames"), errUsage)
	}
	bar.start(m.Title)
	bar.via(m)
	v, err := videoOf(env.HTTP, m, dir, bar)
	if err != nil {
		return nil, err
	}
	v.env = env
	return v, nil
}

// localVideo 以内容标识 id 定缓存目录，text 与 frame 对同一文件共用检测结果。
func localVideo(path, id, dir string) (*video, error) {
	if dir == "" {
		cache, err := cacheDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(cache, "frames", download.LocalSite, id)
	}
	return &video{file: path, dir: dir}, nil
}

// videoOf 为已解析的 Media 确定取帧对象；dir 为空时用缓存目录。
func videoOf(c *httpx.Client, m *media.Media, dir string, bar *progress) (*video, error) {
	if m.File != "" {
		return localVideo(m.File, m.ID, dir)
	}
	if dir == "" {
		cache, err := cacheDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(cache, "frames", download.Safe(m.Site), download.Safe(m.ID))
	}
	v := &video{m: m, http: c, dir: dir}
	if saved := downloaded(m); saved != "" {
		bar.note("using the saved file %s", saved)
		v.file = saved
	}
	return v, nil
}

// open 打开来源；size 是远程选流的目标长边。
func (v *video) open(ctx context.Context, size int) (*frame.Source, error) {
	if v.file == "" {
		return frame.Remote(v.http, v.m, size)
	}
	src, err := frame.Local(ctx, v.file)
	if err != nil || v.m == nil {
		return src, err
	}
	src.Name = v.m.ID
	if v.m.Duration > 0 {
		src.Duration = v.m.Duration.D()
	}
	return src, nil
}

// scenes 扫描画面切换；远程时取最小的流专用于检测。
func (v *video) scenes(ctx context.Context, from, to time.Duration, bar *progress) ([]frame.Change, error) {
	scan, err := v.open(ctx, frame.ScanSize)
	if err != nil {
		return nil, err
	}
	defer scan.Close()
	bar.note("scanning %s for scene changes", rangeText(from, to))
	o := frame.SceneOptions{
		Threshold: frame.DefaultThreshold,
		MinGap:    frame.DefaultMinGap,
		Progress:  func(p int) { bar.percent("scene scan", p) },
	}
	return scan.Scenes(ctx, from, to, o, v.dir)
}

func rangeText(from, to time.Duration) string {
	if from == 0 && to == 0 {
		return "the whole video"
	}
	if to == 0 {
		return "from " + frame.Stamp(from)
	}
	return frame.Stamp(from) + "–" + frame.Stamp(to)
}

// downloaded 在下载目录（配置 output，及当前目录）里找文件名带 [ID] 的视频。
func downloaded(m *media.Media) string {
	dirs := []string{"."}
	if out := configValue("output"); out != "" {
		dirs = append([]string{out}, dirs...)
	}
	for _, d := range dirs {
		matches, _ := filepath.Glob(filepath.Join(d, `*\[`+globEscape(m.ID)+`\].*`))
		for _, p := range matches {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".mp4", ".webm", ".mkv", ".mov", ".m4v":
				return p
			}
		}
	}
	return ""
}

// sceneTimes 扫描画面切换并给出取帧时刻与各时刻的变化分数。超出张数上限时保留变化最大的几处并警告，不报错：
// 切换次数事先无从得知。
func (p framePlan) sceneTimes(ctx context.Context, v *video, src *frame.Source, bar *progress) ([]time.Duration, map[time.Duration]float64, error) {
	from, to := p.from, p.to
	if src.Duration > 0 && from >= src.Duration {
		return nil, nil, pastEnd(from, src.Duration)
	}
	if src.Duration > 0 && to >= src.Duration {
		to = 0
	}
	changes, err := v.scenes(ctx, from, to, bar)
	if err != nil {
		return nil, nil, err
	}
	if span := cmp.Or(to, src.Duration) - from; frame.Dense(changes, span) {
		bar.warn(helpText("%s 内画面切换 %d 次，可去掉 --scenes 查看均匀采样的概览图", "Found %[2]d scene changes in %[1]s. Omit --scenes for an evenly spaced preview"), span.Round(time.Second), len(changes))
	}
	limit := cmp.Or(p.cols*p.rows, maxFrames)
	if len(changes) > limit {
		bar.warn(helpText("画面切换 %d 次，保留 %d 张。可用 --from 和 --to 缩小范围", "Keeping %[2]d of %[1]d scene changes. Narrow the range with --from and --to"), len(changes), limit)
		changes = biggest(changes, limit)
	}
	times := make([]time.Duration, len(changes))
	scores := make(map[time.Duration]float64, len(changes))
	for i, c := range changes {
		times[i], scores[c.At] = c.At, math.Round(c.Score*10)/10
	}
	return times, scores, nil
}

// biggest 保留起点与变化最大的 n-1 处，按时刻排序。
func biggest(changes []frame.Change, n int) []frame.Change {
	rest := slices.Clone(changes[1:])
	slices.SortStableFunc(rest, func(a, b frame.Change) int { return cmp.Compare(b.Score, a.Score) })
	out := append([]frame.Change{changes[0]}, rest[:n-1]...)
	slices.SortFunc(out, func(a, b frame.Change) int { return cmp.Compare(a.At, b.At) })
	return out
}

// framePlan 在打开视频前解析参数。区间的结尾要等得知视频时长后才能落定：未给出或超过片尾时取到片尾。
type framePlan struct {
	cols, rows     int
	from, to, step time.Duration
	anchor         time.Duration   // 用户点名的时刻（--from，或 --around 的中心），须在片内
	at             []time.Duration // 仅 --at
}

func (o frameOptions) plan() (framePlan, error) {
	var p framePlan
	switch {
	case o.scenes && (o.at != "" || o.around != "" || o.every != ""):
		return p, fmt.Errorf(helpText("%w: --scenes 不能和 --at、--around 或 --every 同用", "%w: --scenes cannot be combined with --at, --around or --every"), errUsage)
	case o.at != "" && o.every != "":
		return p, incompatible("--at", "--every")
	case o.at != "" && o.around != "":
		return p, incompatible("--at", "--around")
	case (o.at != "" || o.around != "") && (o.from != "" || o.to != ""):
		return p, fmt.Errorf(helpText("%w: --at、--around、时间范围（--from 和 --to）只能选一种", "%w: choose --at, --around or a range (--from and --to)"), errUsage)
	}
	var err error
	p.cols, p.rows, err = parseGrid(o.grid)
	if err != nil {
		return p, err
	}
	if p.cols == 0 && o.at == "" && o.around == "" && o.every == "" && !o.scenes {
		p.cols, p.rows = 4, 3
	}
	if o.at != "" {
		p.at, err = parseClocks(o.at)
		if err != nil {
			return p, fmt.Errorf("%w: --at: %v", errUsage, err)
		}
		if len(p.at) == 0 || len(p.at) > maxFrames {
			return p, fmt.Errorf(helpText("%w: --at 请指定 1 到 %d 个时刻", "%w: specify 1 to %d times with --at"), errUsage, maxFrames)
		}
		return p, nil
	}
	if o.every != "" {
		p.step, err = parseStep(o.every)
		if err != nil {
			return p, fmt.Errorf("%w: --every: %v", errUsage, err)
		}
	}
	if o.around != "" {
		center, err := parseClock(o.around)
		if err != nil {
			return p, fmt.Errorf("%w: --around: %v", errUsage, err)
		}
		p.anchor = center
		p.from, p.to = max(0, center-aroundSpan), center+aroundSpan
		p.step = cmp.Or(p.step, time.Second)
	} else {
		p.from, p.to, err = timeRange(o.from, o.to)
		if err != nil {
			return p, err
		}
		p.anchor = p.from
	}
	if p.to > 0 && !o.scenes {
		_, err = p.sample(p.to) // 张数超限时不必等联网
	}
	return p, err
}

func (p framePlan) sample(to time.Duration) ([]time.Duration, error) {
	if p.step == 0 {
		return spread(p.from, to, p.cols*p.rows), nil
	}
	count := int((to-p.from)/p.step) + 1
	if count > maxFrames {
		return nil, fmt.Errorf(helpText("%w: 需要 %d 张图，最多 %d 张。请增大 --every 间隔或缩小时间范围", "%w: requested %d frames, limit %d. Increase --every or shorten the range"), errUsage, count, maxFrames)
	}
	times := make([]time.Duration, count)
	for i := range times {
		times[i] = p.from + time.Duration(i)*p.step
	}
	return times, nil
}

func (p framePlan) times(dur time.Duration) ([]time.Duration, error) {
	if len(p.at) == 0 {
		if dur == 0 && p.to == 0 {
			return nil, fmt.Errorf(helpText("%w: 无法确定视频时长，请指定结束时间，例如 --to 1:30", "%w: unknown video duration. Set an end time, e.g. --to 1:30"), errUsage)
		}
		if dur > 0 && p.anchor >= dur {
			return nil, pastEnd(p.anchor, dur)
		}
		to := p.to
		if dur > 0 && (to == 0 || to >= dur) {
			to = max(p.from, dur-time.Second)
		}
		return p.sample(to)
	}
	for _, t := range p.at {
		if dur > 0 && t >= dur {
			return nil, pastEnd(t, dur)
		}
	}
	return p.at, nil
}

func pastEnd(at, dur time.Duration) error {
	return fmt.Errorf(helpText("%w: %s 超过了视频时长 %s", "%w: %s is past the end of the video (duration %s)"), errUsage, frame.Stamp(at), frame.Stamp(dur))
}

// spread 在 [from, to] 上均匀取 n 个时刻，首尾都取到。
func spread(from, to time.Duration, n int) []time.Duration {
	if n == 1 {
		return []time.Duration{from}
	}
	out := make([]time.Duration, n)
	for i := range n {
		out[i] = (from + (to-from)*time.Duration(i)/time.Duration(n-1)).Round(time.Second)
	}
	return slices.Compact(out)
}

// parseGrid 读取 COLSxROWS，如 4x3；空串返回 0, 0。
func parseGrid(s string) (int, int, error) {
	if s == "" {
		return 0, 0, nil
	}
	a, b, ok := strings.Cut(strings.ToLower(s), "x")
	c, err1 := strconv.Atoi(a)
	r, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || c < 1 || r < 1 || c > 10 || r > 10 {
		return 0, 0, fmt.Errorf(helpText("%w: --grid 请填写列数和行数，例如 4x3，行列各为 1 到 10", "%w: use --grid 4x3 for 4 columns and 3 rows (1 to 10 each)"), errUsage)
	}
	return c, r, nil
}

func fileClock(t time.Duration) string { return strings.ReplaceAll(frame.Stamp(t), ":", "-") }

func globEscape(s string) string {
	return strings.NewReplacer("[", `\[`, "]", `\]`, "*", `\*`, "?", `\?`).Replace(s)
}
