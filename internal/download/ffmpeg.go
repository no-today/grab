// download 模块的 FFmpeg 边界。
// 视频侧只做无损操作：分离流合流、HLS/DASH 清单转存、字幕封装；唯一转码是 SpeechWAV 输出 PCM WAV。
// 另探测本地文件，并取出没有索引的内嵌字幕。
// 路径取自 GRAB_FFMPEG，未设置时查 PATH。
package download

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
)

// EnvFFmpeg 指定 ffmpeg 路径，覆盖 PATH 查找；Downloader.FFmpeg 显式给出时以其为准。
const EnvFFmpeg = "GRAB_FFMPEG"

type ffmpeg struct{ path string }

func findFFmpeg(override string) (*ffmpeg, error) {
	name := cmp.Or(override, os.Getenv(EnvFFmpeg), "ffmpeg")
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, media.Errorf(media.ErrNeedsRuntime, "", "this download needs FFmpeg: install it or set %s", EnvFFmpeg)
	}
	return &ffmpeg{path: path}, nil
}

// merge 把视频文件与音频文件无损封装为 out。
func (f *ffmpeg) merge(ctx context.Context, video, audio, out string, dur time.Duration, report func(pct int, size int64)) error {
	return f.runReporting(ctx, dur, report, "-i", video, "-i", audio, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy", "-movflags", "+faststart", out)
}

// remux 拉取 HLS/DASH 清单并无损封装为 out。请求头经 -headers 传递。
func (f *ffmpeg) remux(ctx context.Context, url string, header map[string]string, out string, dur time.Duration, report func(pct int, size int64)) error {
	var args []string
	if len(header) > 0 {
		var b strings.Builder
		for k, v := range header {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
		args = append(args, "-headers", b.String())
	}
	// 网络抖动（连接被中途断开、分片读到一半 EOF）时由 ffmpeg 在输入端重连并从断点续读该分片，
	// 避免整条转存失败。不可加 reconnect_at_eof：它会在每个分片正常结束时也重连，HLS 下直接卡死。
	if strings.HasPrefix(url, "http") { // reconnect 选项只属于 http 协议，本地清单不认
		args = append(args,
			"-reconnect", "1", "-reconnect_streamed", "1",
			"-reconnect_on_network_error", "1", "-reconnect_on_http_error", "5xx",
			"-reconnect_delay_max", "10", "-rw_timeout", "30000000")
	}
	args = append(args, "-i", url, "-c", "copy", "-movflags", "+faststart", out)
	return f.runReporting(ctx, dur, report, args...)
}

// embed 把字幕轨以 mov_text 写入 MP4，音视频流原样复制并标注语言；输入原有的字幕轨被替换，重复嵌入不叠加。
func (f *ffmpeg) embed(ctx context.Context, video string, subs []SubtitleFile, out string, dur time.Duration, report func(pct int, size int64)) error {
	args := []string{"-i", video}
	for _, s := range subs {
		args = append(args, "-i", s.Path)
	}
	args = append(args, "-map", "0:v?", "-map", "0:a?")
	for i := range subs {
		args = append(args, "-map", fmt.Sprintf("%d:s:0", i+1))
	}
	args = append(args, "-c", "copy", "-c:s", "mov_text")
	for i, s := range subs {
		args = append(args, fmt.Sprintf("-metadata:s:s:%d", i), "language="+iso639_2(s.Sub.Lang))
	}
	args = append(args, "-movflags", "+faststart", out)
	return f.runReporting(ctx, dur, report, args...)
}

// iso639_2 把 BCP 47 主语言转成 MP4 语言字段使用的 ISO 639-2/B 三字母码；未收录的原样返回。
func iso639_2(lang string) string {
	primary, _, _ := strings.Cut(strings.ToLower(lang), "-")
	if code, ok := iso639[primary]; ok {
		return code
	}
	return primary
}

var iso639 = map[string]string{
	"ar": "ara", "de": "ger", "en": "eng", "es": "spa", "fr": "fre", "hi": "hin",
	"id": "ind", "it": "ita", "ja": "jpn", "ko": "kor", "pt": "por", "ru": "rus",
	"th": "tha", "tr": "tur", "vi": "vie", "zh": "chi",
}

// runReporting 执行 ffmpeg，持续报告已输出时长占 dur 的百分比与已输出字节数；dur 未知时百分比恒为 0。成功后必以 100% 收尾。
func (f *ffmpeg) runReporting(ctx context.Context, dur time.Duration, report func(pct int, size int64), args ...string) error {
	cmd := exec.CommandContext(ctx, f.path, append([]string{"-hide_banner", "-loglevel", "error", "-y", "-progress", "pipe:1"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	var pct int
	var size int64
	for sc := bufio.NewScanner(stdout); sc.Scan(); {
		k, v, _ := strings.Cut(sc.Text(), "=")
		n, err := strconv.ParseInt(v, 10, 64)
		switch {
		case k == "progress": // 每组键值的最后一行
			report(pct, size)
		case err != nil: // 还没有输出时为 N/A
		case k == "total_size":
			size = n
		case k == "out_time_us" && dur > 0:
			pct = int(min(100, max(0, 100*n/dur.Microseconds())))
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	report(100, size)
	return nil
}

// probe 返回 ffmpeg 对输入的描述；没有指定输出，必然非零退出，故只看文字。
func (f *ffmpeg) probe(ctx context.Context, in string) string {
	out, _ := exec.CommandContext(ctx, f.path, "-hide_banner", "-nostdin", "-i", in).CombinedOutput()
	return string(out)
}

// FFmpegPath 给出 ffmpeg 路径，查找规则与下载一致；供抽帧（internal/frame）共用。
func FFmpegPath() (string, error) {
	f, err := findFFmpeg("")
	if err != nil {
		return "", err
	}
	return f.path, nil
}
