// cli 模块的 text 子命令。
// 把视频变成文字输出到 stdout，默认按段标时，--plain 只留正文。优先选用指定语言的字幕，改用其他语言或听写时提示。
package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/frame"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/screen"
	"github.com/no-today/grab/internal/subtitle"
	"github.com/no-today/grab/internal/transcript"
)

type textOptions struct {
	langs    string
	track    int
	speech   bool
	plain    bool
	srt      bool
	from, to string
	limit    int
	scenes   bool
	screen   bool
}

func textExamples() string {
	return helpText(`  grab text "链接"                    带时间的文字稿
  grab text "链接" --plain > 稿子.txt   保存纯正文
  grab text "链接" --from 1:00 --to 3:00
  grab text ./会议.mp4                 本地视频或录音`,
		`  grab text "URL"                      Get a timestamped transcript
  grab text "URL" --plain > notes.txt  Save plain text
  grab text "URL" --from 1:00 --to 3:00
  grab text ./meeting.mp4              Use a local video or recording`)
}

func newText(g *globals, stdout, stderr io.Writer) *cobra.Command {
	var o textOptions
	cmd := &cobra.Command{
		Use:               helpText("text 链接或文件...", "text URL_OR_FILE..."),
		Short:             helpText("优先读字幕，没有字幕时用本机语音识别。", "Use subtitles when available, otherwise transcribe the audio locally."),
		Example:           textExamples(),
		Args:              usageArgs(cobra.MinimumNArgs(1)),
		ValidArgsFunction: completeInput,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runText(cmd.Context(), g, o, args, cmd.InOrStdin(), stdout, stderr)
		},
	}
	fs := cmd.Flags()
	fs.BoolVar(&o.plain, "plain", false, helpText("只要正文，去掉标题和时间", "Omit the heading and timestamps"))
	fs.BoolVar(&o.srt, "srt", false, helpText("输出 SRT 字幕", "Print SRT subtitles"))
	fs.StringVar(&o.langs, "lang", "", helpText("优先选择的字幕语言，如 `zh`。听写时用 --speech --lang en 指定英语", "Prefer a language, e.g. `en`. With --speech, set the spoken language."))
	fs.IntVar(&o.track, "track", 0, helpText("使用第 `N` 条字幕，序号见 grab info", "Use subtitle track `N` as numbered by grab info"))
	fs.BoolVar(&o.speech, "speech", false, helpText("跳过字幕，直接听写", "Transcribe audio even if subtitles exist"))
	fs.BoolVar(&o.scenes, "scenes", false, helpText("标出画面切换的时刻", "Mark scene changes"))
	fs.BoolVar(&o.screen, "screen", false, helpText("同时读出画面上的文字（macOS）", "Include text shown on screen (macOS)"))
	rangeFlags(cmd, &o.from, &o.to)
	fs.IntVar(&o.limit, "limit", 0, helpText("只转写列表中的前 `N` 条", "Transcribe the first `N` videos in a list"))
	cmd.RegisterFlagCompletionFunc("lang", completeSubs)
	return cmd
}

func runText(ctx context.Context, g *globals, o textOptions, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	switch {
	case o.track < 0:
		return fmt.Errorf(helpText("%w: --track 从 1 开始", "%w: --track starts at 1"), errUsage)
	case o.track > 0 && o.speech:
		return incompatible("--track", "--speech")
	case o.track > 0 && o.langs != "":
		return incompatible("--track", "--lang")
	case o.srt && o.scenes:
		return incompatible("--srt", "--scenes")
	case o.srt && o.screen:
		return incompatible("--srt", "--screen")
	case o.plain && o.scenes:
		return incompatible("--plain", "--scenes")
	case o.srt && o.plain:
		return incompatible("--srt", "--plain")
	}
	urls, err := readURLs(args, stdin)
	if err != nil {
		return err
	}
	from, to, err := timeRange(o.from, o.to)
	if err != nil {
		return err
	}
	if onlyLocal(urls) {
		// 本地文件用不上登录状态，不去读浏览器。
		c := *g
		c.cookies, c.fromBrowser = "", ""
		g = &c
	}
	env, err := g.env(ctx)
	if err != nil {
		return err
	}
	cache, err := cacheDir()
	if err != nil {
		return err
	}
	bar := g.progress(stderr)
	topt := transcript.Options{
		Downloader: &download.Downloader{HTTP: env.HTTP, Connections: defaultConnections, Progress: bar.update},
		Langs:      splitList(o.langs),
		Track:      o.track,
		Speech:     o.speech,
		CacheDir:   cache,
		Progress:   func(p int) { bar.percent("speech to text", p) },
		Notify:     func(msg string) { bar.note("%s", msg) },
	}
	if o.speech && len(topt.Langs) > 0 {
		topt.SpeechLang, _, _ = strings.Cut(topt.Langs[0], "-")
	}
	r := &runner{local: topt.Downloader.Local, reg: g.reg, env: env, json: g.json, limit: o.limit, stdout: stdout, stderr: stderr, bar: bar}
	first := true
	return r.run(ctx, urls, func(ctx context.Context, m *media.Media) (any, error) {
		t, err := transcript.Get(ctx, m, topt)
		if err != nil {
			return nil, err
		}
		for _, w := range t.Warnings {
			bar.warn("%s", w)
		}
		if !o.speech && len(topt.Langs) > 0 {
			// 文字稿与 JSON 供程序和 agent 读取，固定用英文；终端提示跟随语言。
			switch {
			case t.Source == transcript.FromSpeech:
				t.Warnings = append(t.Warnings, fmt.Sprintf("no usable subtitles for %s; transcribed the audio instead", o.langs))
				bar.warn(helpText("没有可用的 %s 字幕，已改用语音识别", "no usable subtitles for %s; transcribed the audio instead"), o.langs)
			case len(download.PickSubtitles(m.Subtitles, topt.Langs)) == 0:
				t.Warnings = append(t.Warnings, fmt.Sprintf("no subtitles for %s; using %s subtitles instead", o.langs, cmp.Or(t.Lang, "unlabelled")))
				bar.warn(helpText("没有 %s 字幕，已改用 %s 字幕", "no subtitles for %s; using %s subtitles instead"), o.langs, cmp.Or(t.Lang, "?"))
			}
		}
		t.Segments = clip(t.Segments, from, to)
		t.Quiet = clipSpans(t.Quiet, from, to)
		if o.scenes || o.screen {
			if err := lookAtPicture(ctx, env.HTTP, m, t, from, to, o, bar); err != nil {
				return nil, err
			}
		}
		bar.finish()
		if !g.json {
			if !first && !o.srt {
				fmt.Fprintln(stdout)
			}
			first = false
			printTranscript(stdout, t, o)
		}
		return t, nil
	})
}

// onlyLocal 报告参数是否全为本地文件。
func onlyLocal(args []string) bool {
	return !slices.ContainsFunc(args, func(a string) bool {
		ok, _ := localFile(a)
		return !ok
	})
}

func printTranscript(w io.Writer, t *transcript.Transcript, o textOptions) {
	if o.srt {
		fmt.Fprint(w, subtitle.SRT(t.Segments))
		return
	}
	if !o.plain {
		fmt.Fprintf(w, "# %s\n", t.Title)
		var meta []string
		if t.Author != "" {
			meta = append(meta, t.Author)
		}
		if !t.Published.IsZero() {
			meta = append(meta, t.Published.Format(time.DateOnly))
		}
		if t.Duration > 0 {
			meta = append(meta, t.Duration.D().Round(time.Second).String())
		}
		meta = append(meta, t.URL)
		fmt.Fprintln(w, strings.Join(meta, " · "))
		fmt.Fprintf(w, "text from: %s (%s)\n", t.Source, cmp.Or(t.Lang, "language not stated"))
		if len(t.Segments) == 0 {
			fmt.Fprintln(w, "no speech: nothing is said in this video (music or silence); the picture carries it, look with grab frame or grab text --screen")
		}
		for _, warn := range t.Warnings {
			fmt.Fprintf(w, "warning: %s\n", warn)
		}
		if len(t.Screen) > 0 {
			fmt.Fprintf(w, "screen: %d passages of on-screen text, marked (on screen)\n", len(t.Screen))
		}
		if len(t.Scenes) > 0 {
			fmt.Fprintf(w, "scenes: %d picture changes marked in the text\n", len(t.Scenes))
		}
		if len(t.Chapters) > 0 {
			fmt.Fprintln(w, "chapters:")
			for _, c := range t.Chapters {
				fmt.Fprintf(w, "  [%s] %s\n", subtitle.Clock(c.Start.D()), c.Title)
			}
		}
		fmt.Fprintln(w)
	}
	segs := subtitle.Paragraphs(t.Segments)
	marks := make([]subtitle.Segment, 0, len(t.Quiet)+len(t.Scenes))
	if !o.plain {
		for _, q := range t.Quiet {
			marks = append(marks, quietLine(q, t.AudioOnly))
		}
	}
	for _, s := range t.Scenes {
		marks = append(marks, subtitle.Segment{Start: s, End: s, Text: "(scene change)"})
	}
	for _, s := range t.Screen {
		marks = append(marks, subtitle.Segment{Start: s.Start, End: s.End, Text: "(on screen) " + s.Text})
	}
	slices.SortStableFunc(marks, func(a, b subtitle.Segment) int { return cmp.Compare(a.Start, b.Start) })
	fmt.Fprint(w, subtitle.Text(withMarks(segs, marks), !o.plain))
}

// withMarks 把提示行（无口播、画面切换）按时刻插入正文，提醒读者这里要看画面。marks 按时刻升序。
func withMarks(segs, marks []subtitle.Segment) []subtitle.Segment {
	out := make([]subtitle.Segment, 0, len(segs)+len(marks))
	for _, s := range segs {
		for len(marks) > 0 && marks[0].Start <= s.Start {
			out = append(out, marks[0])
			marks = marks[1:]
		}
		out = append(out, s)
	}
	return append(out, marks...)
}

// lookAtPicture 按 --scenes、--screen 检测画面切换、读出画面文字，写入 t。
// 切换过密（实拍画面）时不标记切换，只警告：此时标记不再指向内容变化；读画面文字则改为均匀采样。
func lookAtPicture(ctx context.Context, c *httpx.Client, m *media.Media, t *transcript.Transcript, from, to time.Duration, o textOptions, bar *progress) error {
	if t.AudioOnly {
		return media.Errorf(media.ErrUnsupported, "", helpText("%s 只有声音，没有画面，请去掉 --scenes 和 --screen", "%s has sound but no picture; drop --scenes and --screen"), m.File)
	}
	if dur := m.Duration.D(); dur > 0 && to >= dur {
		to = 0 // 超过片尾即取到片尾
	}
	v, err := videoOf(c, m, "", bar)
	if err != nil {
		return err
	}
	changes, err := v.scenes(ctx, from, to, bar)
	if err != nil {
		return err
	}
	if o.scenes {
		if frame.Dense(changes, cmp.Or(to, m.Duration.D())-from) {
			bar.warn("the picture changes all the time (live footage?); scene marks left out, use grab frame instead")
		} else {
			for _, c := range changes[1:] {
				t.Scenes = append(t.Scenes, media.Seconds(c.At))
			}
		}
	}
	if !o.screen {
		return nil
	}
	src, err := v.open(ctx, screen.Size)
	if err != nil {
		return err
	}
	defer src.Close()
	bar.note("reading the text on screen")
	t.Screen, err = screen.Read(ctx, src, screen.Options{
		From: from, To: to, Duration: m.Duration.D(), Changes: changes, Speech: t.Segments, Dir: v.dir,
		Progress: func(p int) { bar.percent("reading the screen", p) },
	})
	return err
}

func quietLine(q subtitle.Span, audioOnly bool) subtitle.Segment {
	d := (q.End.D() - q.Start.D()).Round(time.Second)
	if audioOnly {
		return subtitle.Segment{Start: q.Start, End: q.End, Text: fmt.Sprintf("(no speech for %s)", d)}
	}
	return subtitle.Segment{Start: q.Start, End: q.End, Text: fmt.Sprintf("(no speech for %s: the picture may carry this part)", d)}
}

// clipSpans 保留与 [from, to) 有交集的区间；to 为 0 表示到结尾。
func clipSpans(spans []subtitle.Span, from, to time.Duration) []subtitle.Span {
	var out []subtitle.Span
	for _, s := range spans {
		if s.End.D() > from && (to == 0 || s.Start.D() < to) {
			out = append(out, s)
		}
	}
	return out
}

// clip 保留与 [from, to) 有交集的片段；to 为 0 表示到结尾。
func clip(segs []subtitle.Segment, from, to time.Duration) []subtitle.Segment {
	if from == 0 && to == 0 {
		return segs
	}
	var out []subtitle.Segment
	for _, s := range segs {
		if s.End.D() > from && (to == 0 || s.Start.D() < to) {
			out = append(out, s)
		}
	}
	return out
}

// cacheDir 是语音模型与识别结果的缓存根目录，可用 GRAB_CACHE 覆盖。
func cacheDir() (string, error) {
	if d := os.Getenv("GRAB_CACHE"); d != "" {
		return d, nil
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "grab"), nil
}
