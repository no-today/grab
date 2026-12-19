// download 模块入口。
// 按 Media 形态（视频 / 图集）编排取流、合流、落盘；临时文件以 .part 结尾，成功后原子改名。
package download

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

const partSuffix = ".part"

// ErrPaused 标记被中断、但已完成分段保留在断点里的下载：重新运行即可接着下。
var ErrPaused = errors.New("download paused")

// Event 是一次进度更新，Done 与 Total 以字节计，Total 为 0 表示总量未知；Percent 为真时 Done 是百分数。
type Event struct {
	Stage   string
	Done    int64
	Total   int64
	Percent bool
}

type Downloader struct {
	HTTP        *httpx.Client
	FFmpeg      string // ffmpeg 路径，空则在 PATH 中查找
	Connections int    // 单文件分段并发数
	Progress    func(Event)
}

// Download 把 m 落盘到 dir，返回生成的文件路径。
func (d *Downloader) Download(ctx context.Context, m *media.Media, spec Spec, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	stem := filepath.Join(dir, FileName(m))
	if len(m.Formats) == 0 && len(m.Images) > 0 {
		return d.gallery(ctx, m, stem)
	}
	plan, err := Select(m, spec)
	if err != nil {
		return nil, err
	}
	if f := plan.Single(); f != nil {
		out, err := d.one(ctx, m, f, stem, f.Kind.String())
		return []string{out}, err
	}
	out := stem + ".mp4"
	if exists(out) {
		d.emit(Event{Stage: "already saved"})
		return []string{out}, nil
	}
	ff, err := findFFmpeg(d.FFmpeg)
	if err != nil {
		return nil, err
	}
	vpath, err := d.one(ctx, m, plan.Video, stem+".f"+plan.Video.ID, "video")
	if err != nil {
		return nil, err
	}
	apath, err := d.one(ctx, m, plan.Audio, stem+".f"+plan.Audio.ID, "audio")
	if err != nil {
		return nil, err
	}
	if err := ff.merge(ctx, vpath, apath, out+partSuffix+".mp4", m.Duration.D(), d.timed("merge", m.Duration.D())); err != nil {
		return nil, err
	}
	if err := os.Rename(out+partSuffix+".mp4", out); err != nil {
		return nil, err
	}
	os.Remove(vpath)
	os.Remove(apath)
	return []string{out}, nil
}

// one 取一条流到 stem.ext；目标已存在则跳过。清单协议交给 FFmpeg（不续传），直链走分段并发与续传。
func (d *Downloader) one(ctx context.Context, m *media.Media, f *media.Format, stem, stage string) (string, error) {
	header := m.HeadersFor(f)
	if f.Protocol == media.HLS || f.Protocol == media.DASH {
		out := stem + ".mp4"
		if exists(out) {
			return out, nil
		}
		ff, err := findFFmpeg(d.FFmpeg)
		if err != nil {
			return "", err
		}
		report := d.timed(stage+" ("+string(f.Protocol)+")", m.Duration.D())
		if err := ff.remux(ctx, f.URL, header, out+partSuffix+".mp4", m.Duration.D(), report); err != nil {
			return "", err
		}
		return out, os.Rename(out+partSuffix+".mp4", out)
	}
	out := stem + "." + cmpExt(f.Ext, "mp4")
	return out, d.fetch(ctx, f.URL, header, out, stage, m.Site+"/"+m.ID+"/"+f.ID)
}

func (d *Downloader) gallery(ctx context.Context, m *media.Media, stem string) ([]string, error) {
	var outs []string
	for i, img := range m.Images {
		ext := strings.TrimPrefix(path.Ext(strings.SplitN(img.URL, "?", 2)[0]), ".")
		if ext == "" || len(ext) > 5 {
			ext = "jpg"
		}
		out := fmt.Sprintf("%s_%02d.%s", stem, i+1, ext)
		if err := d.fetch(ctx, img.URL, m.Headers, out, fmt.Sprintf("image %d/%d", i+1, len(m.Images)), img.URL); err != nil {
			return outs, err
		}
		outs = append(outs, out)
	}
	return outs, nil
}

// File 把任意直链落到 out，复用分段并发与断点续传；out 已存在则跳过。
func (d *Downloader) File(ctx context.Context, url, out, stage string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return d.fetch(ctx, url, nil, out, stage, url)
}

// SpeechWAV 把音频转为 16 kHz 单声道 PCM WAV，语音识别引擎的通用输入。dur 用于报告进度，未知为 0。
func (d *Downloader) SpeechWAV(ctx context.Context, in, out string, dur time.Duration) error {
	ff, err := findFFmpeg(d.FFmpeg)
	if err != nil {
		return err
	}
	return ff.runReporting(ctx, dur, d.timed("prepare audio", dur), "-i", in, "-vn", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", out)
}

// fetch 把直链落到 out；out 已存在则跳过。失败时保留 .part 与断点，下次以同一 key 续传。
func (d *Downloader) fetch(ctx context.Context, url string, header map[string]string, out, stage, key string) error {
	if exists(out) {
		return nil
	}
	f := &fetcher{
		http:        d.HTTP,
		connections: d.Connections,
		progress:    func(done, total int64) { d.emit(Event{Stage: stage, Done: done, Total: total}) },
	}
	if err := f.file(ctx, url, header, out+partSuffix, key); err != nil {
		if ctx.Err() != nil && exists(out+partSuffix+resumeSuffix) {
			return fmt.Errorf("%w: %w", ErrPaused, err)
		}
		return err
	}
	return os.Rename(out+partSuffix, out)
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (d *Downloader) emit(e Event) {
	if d.Progress != nil {
		d.Progress(e)
	}
}

// percent 开始一个以百分比计的阶段，返回其进度回调；同一数值只报一次，可并发调用。
func (d *Downloader) percent(stage string) func(pct int) {
	d.emit(Event{Stage: stage, Percent: true})
	var last atomic.Int64
	return func(pct int) {
		if p := int64(pct); last.Swap(p) != p {
			d.emit(Event{Stage: stage, Done: p, Percent: true})
		}
	}
}

// timed 开始一个由 ffmpeg 执行的阶段：时长已知时报告百分比，未知时报告已输出的字节数。
func (d *Downloader) timed(stage string, dur time.Duration) func(pct int, size int64) {
	if dur <= 0 {
		d.emit(Event{Stage: stage})
		return func(_ int, size int64) { d.emit(Event{Stage: stage, Done: size}) }
	}
	report := d.percent(stage)
	return func(pct int, _ int64) { report(pct) }
}

func cmpExt(ext, fallback string) string {
	if ext == "" {
		return fallback
	}
	return ext
}
