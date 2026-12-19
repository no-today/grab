// transcript 模块的编排器。
// 把一条 Media 变成带时间的文字：优先字幕（原声语言、人工优先），无字幕时取音频交给语音识别，识别结果与文件内嵌字幕按站点与 ID 缓存。
// 本地文件（Media.File 非空）走同一流程，省去下载。
package transcript

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/no-today/grab/internal/asr"
	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

// Source 说明文字从何而来，决定可信度：人工字幕 > 自动字幕 ≈ 语音识别。
type Source string

const (
	FromSubtitle     Source = "subtitle"      // 上传者提供的字幕
	FromAutoSubtitle Source = "auto_subtitle" // 站点自动生成的字幕
	FromSpeech       Source = "speech"        // 本机语音识别
)

// Transcript 是一条视频的文字稿及其来源。
type Transcript struct {
	URL       string             `json:"url"`
	Site      string             `json:"site"`
	ID        string             `json:"id"`
	Title     string             `json:"title,omitempty"`
	Author    string             `json:"author,omitempty"`
	Published time.Time          `json:"published,omitzero"`
	Duration  media.Seconds      `json:"duration,omitempty"`
	AudioOnly bool               `json:"audio_only,omitempty"` // 没有画面的本地录音
	Lang      string             `json:"lang,omitempty"`
	Source    Source             `json:"source"`
	Warnings  []string           `json:"warnings,omitempty"` // 结果可能有误之处，如识别循环
	Chapters  []media.Chapter    `json:"chapters,omitempty"`
	Quiet     []subtitle.Span    `json:"quiet,omitempty"`  // 无口播区间：画面可能在独自表达
	Scenes    []media.Seconds    `json:"scenes,omitempty"` // 画面切换时刻，由调用方按需检测后填入
	Screen    []subtitle.Segment `json:"screen,omitempty"` // 画面上的文字（幻灯片、烧录字幕），由调用方按需读出后填入
	Segments  []subtitle.Segment `json:"segments"`
}

// Options 控制取文字的方式。
type Options struct {
	Downloader *download.Downloader
	Langs      []string // 偏好的字幕语言，按序；无匹配时退回原声语言
	Track      int      // 指定第几条字幕轨（从 1 起），0 为按语言挑选
	Speech     bool     // 跳过字幕，直接语音识别
	SpeechLang string   // 语音识别的说话语言；空串时由 whisper 据开头 30 秒探测
	CacheDir   string   // 模型与识别结果的缓存根目录
	// Progress 报告语音识别进度（0–100）；下载类进度经 Downloader 自身回调报告。
	Progress func(percent int)
	// Notify 报告阶段切换，如改走语音识别、命中缓存，让调用方知道耗时从何而来。
	Notify func(msg string)
}

func (o Options) notify(format string, args ...any) {
	if o.Notify != nil {
		o.Notify(fmt.Sprintf(format, args...))
	}
}

// Get 取 m 的文字稿，附章节与无口播区间；只有声音标注（[Music]、*music*）的片段不算口播。
func Get(ctx context.Context, m *media.Media, o Options) (*Transcript, error) {
	t, err := text(ctx, m, o)
	if err != nil {
		return nil, err
	}
	t.Segments = subtitle.DropSounds(t.Segments)
	t.Chapters = m.Chapters
	t.AudioOnly = m.File != "" && !has(m, media.Video)
	t.Quiet = subtitle.Quiet(t.Segments, m.Duration.D())
	return t, nil
}

func text(ctx context.Context, m *media.Media, o Options) (*Transcript, error) {
	t := &Transcript{
		URL: m.PageURL, Site: m.Site, ID: m.ID, Title: m.Title, Author: m.Author,
		Published: m.Published, Duration: m.Duration,
	}
	if !o.Speech {
		found, err := fromSubtitles(ctx, m, t, o)
		if err != nil || found {
			return t, err
		}
	}
	if o.Speech {
		o.notify("transcribing the audio on this machine (--speech)")
	} else if len(m.ImageSubtitles) > 0 {
		names := make([]string, len(m.ImageSubtitles))
		for i, s := range m.ImageSubtitles {
			names[i] = describe(s)
		}
		w := fmt.Sprintf("the subtitles in this file are pictures, not text (%s), and cannot be read; the text comes from speech recognition", strings.Join(names, ", "))
		t.Warnings = append(t.Warnings, w)
		o.notify("%s, which can take a while", w)
	} else {
		o.notify("no subtitles; transcribing the audio on this machine")
	}
	return speech(ctx, m, t, o)
}

// fromSubtitles 用字幕填充 t；没有可用的字幕时返回 false。标为 forced 且确实残缺的轨跳过，改试下一条。
func fromSubtitles(ctx context.Context, m *media.Media, t *Transcript, o Options) (bool, error) {
	if o.Track > len(m.Subtitles) {
		return false, media.Errorf(media.ErrNotFound, "", "no subtitle track %d: this video has %d readable track(s)", o.Track, len(m.Subtitles))
	}
	for subs := m.Subtitles; ; {
		sub := choose(subs, o.Langs)
		if o.Track > 0 {
			sub = &m.Subtitles[o.Track-1]
		}
		if sub == nil {
			return false, nil
		}
		if o.Track == 0 && m.File != "" && len(m.Subtitles) > 1 {
			o.notify("using subtitle track %s; grab info lists all %d, --track N picks another", describe(*sub), len(m.Subtitles))
		}
		body, err := subtitleBody(ctx, m, *sub, o)
		if err != nil {
			return false, err
		}
		segs, err := subtitle.Parse(body, sub.Ext)
		if err != nil {
			return false, media.Wrap(media.ErrChanged, m.Site, err, "subtitle "+sub.Lang)
		}
		if o.Track == 0 && sub.Forced && sparse(segs, m.Duration.D()) {
			w := fmt.Sprintf("skipped the subtitle track %s: it has only %d lines, for foreign dialogue or signs", describe(*sub), len(segs))
			t.Warnings = append(t.Warnings, w)
			o.notify("%s", w)
			skip := *sub
			subs = slices.DeleteFunc(slices.Clone(subs), func(s media.Subtitle) bool { return s == skip })
			continue
		}
		if len(segs) == 0 {
			if o.Track > 0 {
				return false, media.Errorf(media.ErrNotFound, "", "subtitle track %d is empty", o.Track)
			}
			return false, nil
		}
		t.Lang, t.Segments, t.Source = sub.Lang, segs, FromSubtitle
		if sub.Auto {
			t.Source = FromAutoSubtitle
		}
		if download.Embedded(*sub) {
			t.Warnings = append(t.Warnings, "the subtitles come from inside the file, which does not say whether a person or a machine wrote them")
		}
		return true, nil
	}
}

// sparse 报告片段是否少到不可能是全片对白：正片通常每分钟 5 条以上，只译外语的轨不到 2 条。
func sparse(segs []subtitle.Segment, dur time.Duration) bool {
	return float64(len(segs)) < 3*dur.Minutes()
}

// subtitleBody 取字幕正文。从文件内取出可能要读完整部片子，故按内容标识缓存。
func subtitleBody(ctx context.Context, m *media.Media, s media.Subtitle, o Options) (string, error) {
	if !download.Embedded(s) {
		return o.Downloader.FetchSubtitle(ctx, m, s)
	}
	cached := filepath.Join(o.CacheDir, "transcripts", download.Safe(m.Site), download.Safe(m.ID)+"."+download.Safe(s.URL)+"."+s.Ext)
	if raw, err := os.ReadFile(cached); err == nil {
		return string(raw), nil
	}
	body, err := o.Downloader.FetchSubtitle(ctx, m, s)
	if err == nil {
		_ = write(cached, []byte(body)) // 缓存失败不影响本次结果
	}
	return body, err
}

// describe 以语言与轨名称呼一条字幕轨。
func describe(s media.Subtitle) string {
	if d := strings.TrimSpace(s.Lang + " " + s.Name); d != "" {
		return d
	}
	return "unlabelled"
}

// choose 挑选字幕轨：先按偏好语言；否则取原声语言（自动字幕的语言即说话语言），同语言人工轨优先；再否则取第一条人工轨。
func choose(subs []media.Subtitle, langs []string) *media.Subtitle {
	if p := download.PickSubtitles(subs, langs); len(p) > 0 {
		return &p[0]
	}
	for _, s := range subs {
		if s.Auto {
			primary, _, _ := strings.Cut(s.Lang, "-")
			return &download.PickSubtitles(subs, []string{primary})[0]
		}
	}
	for i := range subs {
		if !subs[i].Auto {
			return &subs[i]
		}
	}
	return nil
}

func speech(ctx context.Context, m *media.Media, t *Transcript, o Options) (*Transcript, error) {
	name := download.Safe(m.ID)
	if o.SpeechLang != "" {
		name += "." + download.Safe(o.SpeechLang) // 指定语言的结果与自动探测的结果分开缓存
	}
	cached := filepath.Join(o.CacheDir, "transcripts", download.Safe(m.Site), name+".json")
	if raw, err := os.ReadFile(cached); err == nil {
		var c Transcript
		if json.Unmarshal(raw, &c) == nil && len(c.Segments) > 0 {
			o.notify("transcript from cache: %s", cached)
			t.Source = FromSpeech
			tidy(t, c.Lang, c.Segments)
			return t, nil
		}
	}
	if !has(m, media.Audio) {
		return nil, media.Errorf(media.ErrUnsupported, m.Site, "this item has no audio to transcribe")
	}
	model := filepath.Join(o.CacheDir, "models", asr.Model.File)
	w, err := asr.FindWhisper(model)
	if err != nil {
		return nil, err
	}
	if w.Model == model {
		if err := o.Downloader.File(ctx, asr.Model.URL, model, "speech model (one-time)"); err != nil {
			return nil, err
		}
	}
	tmp, err := os.MkdirTemp("", "grab-speech-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	audio := m.File
	if audio == "" {
		files, err := o.Downloader.Download(ctx, m, download.Spec{AudioOnly: true}, tmp)
		if err != nil {
			return nil, err
		}
		audio = files[0]
	}
	o.notify("speech to text with %s on %s of audio", w.Name(), m.Duration.D().Round(time.Second))
	wav := filepath.Join(tmp, "speech.wav")
	if err := o.Downloader.SpeechWAV(ctx, audio, wav, m.Duration.D()); err != nil {
		return nil, err
	}
	res, err := w.Transcribe(ctx, wav, o.SpeechLang, o.Progress)
	if err != nil {
		return nil, err
	}
	if len(res.Segments) == 0 {
		return nil, media.Errorf(media.ErrNotFound, m.Site, "no speech found in the audio")
	}
	t.Lang, t.Segments, t.Source = res.Lang, res.Segments, FromSpeech
	_ = save(cached, t) // 缓存原始识别结果，清理规则改进后旧缓存同样受益；缓存失败不影响本次结果
	tidy(t, res.Lang, res.Segments)
	return t, nil
}

// tidy 清理识别结果：压缩重复循环并记入警告，中文换全角标点。
func tidy(t *Transcript, lang string, segs []subtitle.Segment) {
	segs, fixed := asr.Collapse(segs)
	if lang == "zh" {
		segs = asr.FullWidth(segs)
	}
	t.Lang, t.Segments = lang, segs
	if len(fixed) == 0 {
		return
	}
	at := make([]string, len(fixed))
	for i, f := range fixed {
		at[i] = subtitle.Clock(f.Start.D())
	}
	t.Warnings = append(t.Warnings, fmt.Sprintf("speech recognition repeated itself at %s; the repeats were cut, check these spots against the audio", strings.Join(at, ", ")))
}

func has(m *media.Media, k media.Kind) bool {
	for _, f := range m.Formats {
		if f.Kind.Has(k) {
			return true
		}
	}
	return false
}

func save(path string, t *Transcript) error {
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return write(path, raw)
}

func write(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
