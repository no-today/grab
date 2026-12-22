// frame 模块入口。为 CLI 探测视频时长，按指定时刻取静帧。
// 输入为本地文件，或 Media 中挑出的一条视频流（经 relay 由 httpx 按 Range 取数据）；每个时刻一次 ffmpeg 定位解码，
// 成品按「来源 + 时刻 + 尺寸」命名，已存在即直接返回。由 cli 的 frame 与 text 子命令、screen 调用。
package frame

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

// parallel 是同时运行的 ffmpeg 数：远程源每个进程各自发 Range 请求，过多会被站点限流。
const parallel = 4

// Source 是可抽帧的视频：本地路径，或经本地 relay 转发的远程流。
type Source struct {
	Name     string        // 成品文件名前缀：站点 ID 或本地文件主干
	Duration time.Duration // 0 表示未知
	input    string        // 交给 ffmpeg -i 的路径或地址
	remote   bool
	ffmpeg   string
	relay    *relay // 远程直链经它转发；清单流与本地文件为 nil
}

// Shot 是一张成品帧。
type Shot struct {
	At   time.Duration
	Path string
	W, H int
}

// Close 释放远程源的 relay。
func (s *Source) Close() {
	if s.relay != nil {
		s.relay.close()
	}
}

// upstream 给 ffmpeg 的报错补上转发器看到的上游原因（如 HTTP 403）；原因留在错误链上，调用方据此换新地址。
func (s *Source) upstream(err error) error {
	if s.relay != nil {
		if cause := s.relay.failure(); cause != nil {
			return fmt.Errorf("%w (upstream: %w)", err, cause)
		}
	}
	return err
}

// Local 打开本地视频文件，时长取自 ffmpeg 的探测输出。
func Local(ctx context.Context, path string) (*Source, error) {
	bin, err := download.FFmpegPath()
	if err != nil {
		return nil, err
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	s := &Source{Name: stem, input: path, ffmpeg: bin}
	s.ProbeDuration(ctx)
	return s, nil
}

// Remote 从 m 挑一条适合 size 的视频流，起本地 relay 供 ffmpeg 按需取数据。HLS/DASH 清单直接交给 ffmpeg。
func Remote(c *httpx.Client, m *media.Media, size int) (*Source, error) {
	f, ok := pick(m.Formats, size)
	if !ok {
		return nil, media.Errorf(media.ErrUnsupported, m.Site, "this item has no video stream to take frames from")
	}
	bin, err := download.FFmpegPath()
	if err != nil {
		return nil, err
	}
	s := &Source{Name: m.ID, Duration: m.Duration.D(), ffmpeg: bin, remote: true}
	header := m.HeadersFor(&f)
	if f.Protocol != media.HTTPS {
		s.input = f.URL
		return s, nil
	}
	addr, r, err := startRelay(c, f.URL, header)
	if err != nil {
		return nil, err
	}
	s.input, s.relay = addr, r
	return s, nil
}

// Grab 在 times 各取一帧到 dir，长边不超过 size。已有的同名成品直接复用。
func (s *Source) Grab(ctx context.Context, times []time.Duration, size int, dir string) ([]Shot, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	shots := make([]Shot, len(times))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for i, t := range times {
		g.Go(func() error {
			path := filepath.Join(dir, fmt.Sprintf("%s_%s_%d.jpg", download.Safe(s.Name), fileStamp(t), size))
			if _, err := os.Stat(path); err != nil {
				err := s.extract(gctx, t, size, path)
				if err != nil && s.remote && gctx.Err() == nil {
					err = s.extract(gctx, t, size, path) // 远程偶发失败（5xx、断流）重试一次
				}
				if err != nil {
					return s.upstream(err)
				}
			}
			w, h, err := dims(path)
			shots[i] = Shot{At: t, Path: path, W: w, H: h}
			return err
		})
	}
	return shots, g.Wait()
}

// extract 用 -ss 前置定位：ffmpeg 从前一个关键帧解码到目标时刻，结果精确到帧，代价只是一个关键帧间隔。
func (s *Source) extract(ctx context.Context, t time.Duration, size int, out string) error {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if s.remote {
		args = append(args, "-rw_timeout", "30000000") // 微秒
	}
	scale := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", size, size)
	tmp := out + ".part.jpg"
	args = append(args, "-ss", seconds(t), "-i", s.input, "-frames:v", "1", "-vf", scale, "-q:v", "3", "-y", tmp)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("frame at %s: ffmpeg: %w: %s", Stamp(t), err, strings.TrimSpace(stderr.String()))
	}
	if _, err := os.Stat(tmp); err != nil {
		return fmt.Errorf("no frame at %s: past the end of the video?", Stamp(t))
	}
	return os.Rename(tmp, out)
}

// ProbeDuration 从 ffmpeg -i 的输出补齐时长，读不到时保留原值。
func (s *Source) ProbeDuration(ctx context.Context) {
	out, _ := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-nostdin", "-i", s.input).CombinedOutput() // 无输出文件，必然非零退出
	if d := download.ParseDuration(string(out)); d > 0 {
		s.Duration = d
	}
}

func dims(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	c, err := jpeg.DecodeConfig(f)
	return c.Width, c.Height, err
}

// Stamp 以 hh:mm:ss 表示时刻，有毫秒时追加 .mmm。
func Stamp(t time.Duration) string {
	ms := t.Milliseconds()
	s := fmt.Sprintf("%02d:%02d:%02d", ms/3_600_000, ms/60_000%60, ms/1000%60)
	if ms%1000 != 0 {
		s += fmt.Sprintf(".%03d", ms%1000)
	}
	return s
}

// fileStamp 是文件名中的时刻，冒号换成短横线。
func fileStamp(t time.Duration) string { return strings.ReplaceAll(Stamp(t), ":", "-") }

func seconds(t time.Duration) string { return strconv.FormatFloat(t.Seconds(), 'f', 3, 64) }

// Sample 一次读取 [from, to) 内每隔 every 取一帧，长边不超过 size，写入 dir。
// 与逐帧定位的 Grab 不同，它顺序解码一遍，适合间隔短、帧数多的场合（如每秒一帧读烧录字幕）。
func (s *Source) Sample(ctx context.Context, from, to, every time.Duration, size int, dir string) ([]Shot, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	prefix := fmt.Sprintf("%s_sample_%s_%s_%s_%d_", download.Safe(s.Name), fileStamp(from), fileStamp(to), every, size)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if s.remote {
		args = append(args, "-rw_timeout", "30000000")
	}
	args = append(args, "-ss", seconds(from))
	if to > 0 {
		args = append(args, "-to", seconds(to))
	}
	scale := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", size, size)
	args = append(args, "-i", s.input, "-an", "-sn",
		"-vf", fmt.Sprintf("fps=1/%s,%s", seconds(every), scale), "-q:v", "3", "-y",
		filepath.Join(dir, prefix+"%05d.jpg"))
	var stderr tail
	cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, s.upstream(fmt.Errorf("sampling frames: ffmpeg: %w: %s", err, stderr.String()))
	}
	var shots []Shot
	for i := 1; ; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%s%05d.jpg", prefix, i))
		w, h, err := dims(path)
		if err != nil {
			break
		}
		shots = append(shots, Shot{At: from + time.Duration(i-1)*every, Path: path, W: w, H: h})
	}
	return shots, nil
}
