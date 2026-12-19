// asr 模块的语音转写边界。
// 输入 16 kHz 单声道 WAV，输出带时间的文字片段；不负责取音频与下载模型。
// 实现调用外部命令 whisper-cli。
package asr

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

// Transcriber 把一段语音转为文字片段。
type Transcriber interface {
	Name() string
	// lang 为说话语言码（如 zh、en）；空串时自动探测。
	Transcribe(ctx context.Context, wav, lang string, progress func(percent int)) (Result, error)
}

// Result 是一次转写的结果。Lang 为识别出的语言码，如 zh、en。
type Result struct {
	Lang     string
	Segments []subtitle.Segment
}

// 环境变量覆盖 whisper-cli 路径与模型文件。
const (
	EnvWhisper      = "GRAB_WHISPER"
	EnvWhisperModel = "GRAB_WHISPER_MODEL"
)

// Model 是默认模型：large-v3-turbo 的 5 bit 量化版，约 550 MB，多语言识别接近 large-v3 而速度快数倍。
var Model = struct{ File, URL string }{
	File: "ggml-large-v3-turbo-q5_0.bin",
	URL:  "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo-q5_0.bin",
}

// zhPrompt 引导 whisper 对普通话输出简体与标点，否则常得到繁体且无标点。
const zhPrompt = "以下是普通话的句子，使用简体中文。"

// Whisper 调用 whisper.cpp 的 whisper-cli。
type Whisper struct {
	Bin   string
	Model string
}

// FindWhisper 定位 whisper-cli；model 为模型文件路径，可为空（由调用方随后补全）。
func FindWhisper(model string) (*Whisper, error) {
	name := cmp.Or(os.Getenv(EnvWhisper), "whisper-cli")
	bin, err := exec.LookPath(name)
	if err != nil {
		return nil, media.Errorf(media.ErrNeedsRuntime, "", "speech to text needs whisper.cpp (whisper-cli): install it or set %s", EnvWhisper)
	}
	return &Whisper{Bin: bin, Model: cmp.Or(os.Getenv(EnvWhisperModel), model)}, nil
}

func (w *Whisper) Name() string { return "whisper.cpp" }

var (
	detectedRe  = regexp.MustCompile(`auto-detected language: (\w+)`)
	progressRe  = regexp.MustCompile(`progress =\s*(\d+)%`)
	errorLineRe = regexp.MustCompile(`(?i)error|failed`)
)

// Transcribe 未给语言时先探测（whisper 只看开头 30 秒，此后锁定该语言），中文时追加简体提示，再完整转写。
func (w *Whisper) Transcribe(ctx context.Context, wav, lang string, progress func(int)) (Result, error) {
	if lang == "" {
		var err error
		if lang, err = w.detect(ctx, wav); err != nil {
			return Result{}, err
		}
	}
	out := filepath.Join(filepath.Dir(wav), "whisper")
	args := []string{"-m", w.Model, "-f", wav, "-l", lang, "-oj", "-of", out, "-np", "-pp"}
	if lang == "zh" {
		args = append(args, "--prompt", zhPrompt)
	}
	if err := w.run(ctx, args, progress); err != nil {
		return Result{}, err
	}
	raw, err := os.ReadFile(out + ".json")
	if err != nil {
		return Result{}, fmt.Errorf("whisper produced no output: %w", err)
	}
	return parseJSON(raw)
}

func (w *Whisper) detect(ctx context.Context, wav string) (string, error) {
	cmd := exec.CommandContext(ctx, w.Bin, "-m", w.Model, "-f", wav, "-l", "auto", "-dl")
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("whisper language detection: %w: %s", err, lastLines(buf.String()))
	}
	if m := detectedRe.FindStringSubmatch(buf.String()); m != nil {
		return m[1], nil
	}
	return "auto", nil
}

// run 执行 whisper-cli，从 stderr 读取进度百分比。
func (w *Whisper) run(ctx context.Context, args []string, progress func(int)) error {
	cmd := exec.CommandContext(ctx, w.Bin, args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		return err
	}
	var tail []string
	sc := bufio.NewScanner(stderr)
	for sc.Scan() {
		line := sc.Text()
		if m := progressRe.FindStringSubmatch(line); m != nil && progress != nil {
			p, _ := strconv.Atoi(m[1])
			progress(p)
		} else if errorLineRe.MatchString(line) {
			tail = append(tail, line)
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("whisper: %w: %s", err, strings.Join(tail, "; "))
	}
	return nil
}

// parseJSON 读取 whisper-cli -oj 的输出：result.language 与 transcription[].offsets（毫秒）。
func parseJSON(raw []byte) (Result, error) {
	var doc struct {
		Result struct {
			Language string `json:"language"`
		} `json:"result"`
		Transcription []struct {
			Offsets struct {
				From int64 `json:"from"`
				To   int64 `json:"to"`
			} `json:"offsets"`
			Text string `json:"text"`
		} `json:"transcription"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Result{}, fmt.Errorf("reading whisper output: %w", err)
	}
	res := Result{Lang: doc.Result.Language}
	for _, t := range doc.Transcription {
		text := strings.TrimSpace(t.Text)
		if text == "" {
			continue
		}
		res.Segments = append(res.Segments, subtitle.Segment{
			Start: media.Seconds(time.Duration(t.Offsets.From) * time.Millisecond),
			End:   media.Seconds(time.Duration(t.Offsets.To) * time.Millisecond),
			Text:  text,
		})
	}
	return res, nil
}

func lastLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-3):], "; ")
}
