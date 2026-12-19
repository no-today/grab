// download 模块的字幕通道。
// 按语言挑选字幕轨并落盘；vtt、srt 原样写入，bcc（B 站 JSON）转为 srt；Embed 把已落盘字幕封装进 MP4。
package download

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/subtitle"
)

// AllSubtitles 作为语言参数时选中全部字幕轨。
const AllSubtitles = "all"

// PickSubtitles 按语言列表挑选字幕轨。语言按前缀匹配（zh 命中 zh-Hans）；同语言人工轨优先于自动轨。
func PickSubtitles(subs []media.Subtitle, langs []string) []media.Subtitle {
	for _, l := range langs {
		if l == AllSubtitles {
			return subs
		}
	}
	var out []media.Subtitle
	for _, want := range langs {
		var pick *media.Subtitle
		for i := range subs {
			s := &subs[i]
			if !langMatch(s.Lang, want) {
				continue
			}
			if pick == nil || (pick.Auto && !s.Auto) {
				pick = s
			}
		}
		if pick != nil && !containsSub(out, *pick) {
			out = append(out, *pick)
		}
	}
	return out
}

// MissingLangs 返回 langs 中没有任何字幕轨匹配的语言；all 不计。
func MissingLangs(subs []media.Subtitle, langs []string) []string {
	var out []string
	for _, want := range langs {
		if want == AllSubtitles {
			continue
		}
		found := false
		for _, s := range subs {
			if langMatch(s.Lang, want) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, want)
		}
	}
	if len(subs) == 0 && slices.Contains(langs, AllSubtitles) {
		out = append(out, AllSubtitles)
	}
	return out
}

// FetchSubtitle 取回一条字幕轨的原始正文，格式见 s.Ext。
func (d *Downloader) FetchSubtitle(ctx context.Context, m *media.Media, s media.Subtitle) (string, error) {
	if m.File != "" {
		return d.localSubtitle(ctx, m, s)
	}
	d.emit(Event{Stage: "subtitle " + s.Lang})
	body, err := d.HTTP.Text(ctx, httpx.Req{URL: s.URL, Header: m.Headers})
	if err != nil {
		return "", fmt.Errorf("subtitle %s: %w", s.Lang, err)
	}
	return body, nil
}

// SubtitleFile 是一条已落盘的字幕轨。
type SubtitleFile struct {
	Path string
	Sub  media.Subtitle
}

// Subtitles 把 subs 写到 Media 文件名主干旁，返回已落盘的字幕。
func (d *Downloader) Subtitles(ctx context.Context, m *media.Media, subs []media.Subtitle, dir string) ([]SubtitleFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	stem := filepath.Join(dir, FileName(m))
	seen := map[string]bool{}
	var outs []SubtitleFile
	for _, s := range subs {
		body, err := d.FetchSubtitle(ctx, m, s)
		if err != nil {
			return outs, err
		}
		ext := s.Ext
		if ext == "bcc" {
			segs, err := subtitle.Parse(body, ext)
			if err != nil {
				return outs, media.Wrap(media.ErrChanged, m.Site, err, "subtitle "+s.Lang)
			}
			body, ext = subtitle.SRT(segs), "srt"
		}
		name := s.Lang
		if s.Auto {
			name += ".auto"
		}
		base := name
		for i := 2; seen[name]; i++ {
			name = fmt.Sprintf("%s.%d", base, i)
		}
		seen[name] = true
		out := stem + "." + name + "." + ext
		if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
			return outs, err
		}
		outs = append(outs, SubtitleFile{Path: out, Sub: s})
	}
	return outs, nil
}

// Embed 把 subs 无损封装进 MP4 视频 video 并删除外挂字幕文件。非 MP4 返回 ErrUnsupported，文件不动。dur 是视频时长，用于报告进度，未知为 0。
func (d *Downloader) Embed(ctx context.Context, video string, subs []SubtitleFile, dur time.Duration) error {
	if ext := strings.ToLower(filepath.Ext(video)); ext != ".mp4" && ext != ".m4v" && ext != ".mov" {
		return media.Errorf(media.ErrUnsupported, "", "subtitles embed into MP4 only, not %s", ext)
	}
	ff, err := findFFmpeg(d.FFmpeg)
	if err != nil {
		return err
	}
	tmp := video + partSuffix + filepath.Ext(video)
	if err := ff.embed(ctx, video, subs, tmp, dur, d.timed("embed subtitles", dur)); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, video); err != nil {
		return err
	}
	for _, s := range subs {
		os.Remove(s.Path)
	}
	return nil
}

func langMatch(have, want string) bool {
	have, want = strings.ToLower(have), strings.ToLower(want)
	return have == want || strings.HasPrefix(have, want+"-")
}

func containsSub(subs []media.Subtitle, s media.Subtitle) bool {
	for _, x := range subs {
		if x.URL == s.URL {
			return true
		}
	}
	return false
}
