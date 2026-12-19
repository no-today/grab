// download 模块的格式选择器。
// 把用户意图（最佳 / 指定 ID / 仅音频 / 画质）映射为一条或两条待取流。
package download

import (
	"cmp"
	"slices"
	"strings"

	"github.com/no-today/grab/internal/media"
)

// Spec 描述格式意图。Format 为空或 "best" 时自动选择；"a+b" 表示视频 a 与音频 b 合流。
type Spec struct {
	Format    string
	AudioOnly bool
	Quality   Quality // 限制带画面的流，独立音轨始终取最好的一条
}

// Plan 是选择结果：Video 与 Audio 均非空时需要合流；仅一项非空时直接落盘。
type Plan struct {
	Video *media.Format
	Audio *media.Format
}

func (p Plan) Single() *media.Format {
	if p.Audio == nil {
		return p.Video
	}
	if p.Video == nil {
		return p.Audio
	}
	return nil
}

func Select(m *media.Media, s Spec) (Plan, error) {
	if len(m.Formats) == 0 {
		return Plan{}, media.Errorf(media.ErrNotFound, m.Site, "no streams to download")
	}
	if s.Format != "" && s.Format != "best" {
		return byID(m, s.Format)
	}
	limit := s.Quality.maxSide(m.Formats)
	audio := best(m.Formats, 0, isAudioOnly, rankAudio)
	if s.AudioOnly {
		if audio == nil {
			audio = best(m.Formats, limit, hasAudio, rankAudio)
		}
		if audio == nil {
			return Plan{}, media.Errorf(media.ErrNotFound, m.Site, "this media has no audio stream")
		}
		return Plan{Audio: audio}, nil
	}
	video := best(m.Formats, limit, hasVideo, rankVideo)
	if video == nil {
		if audio != nil {
			return Plan{Audio: audio}, nil
		}
		return Plan{}, media.Errorf(media.ErrNotFound, m.Site, "no video or audio stream")
	}
	if video.Kind.Has(media.Audio) || audio == nil {
		return Plan{Video: video}, nil
	}
	// 分离流与同画质的合流流并存时，优先单文件，省去合流。
	if muxed := best(m.Formats, limit, isMuxed, rankVideo); muxed != nil && rankVideo(*muxed, *video) >= 0 {
		return Plan{Video: muxed}, nil
	}
	return Plan{Video: video, Audio: audio}, nil
}

func byID(m *media.Media, spec string) (Plan, error) {
	find := func(id string) (*media.Format, error) {
		for i := range m.Formats {
			if m.Formats[i].ID == id {
				return &m.Formats[i], nil
			}
		}
		return nil, media.Errorf(media.ErrNotFound, m.Site, "no format %q: list them with `grab info --json`", id)
	}
	vid, aid, merged := strings.Cut(spec, "+")
	v, err := find(vid)
	if err != nil || !merged {
		return Plan{Video: v}, err
	}
	a, err := find(aid)
	return Plan{Video: v, Audio: a}, err
}

// best 在短边不超过 maxSide（0 为不限）的流中取排名最高的一条。
func best(fs []media.Format, maxSide int, keep func(media.Format) bool, rank func(a, b media.Format) int) *media.Format {
	var picks []*media.Format
	for i := range fs {
		f := &fs[i]
		if !keep(*f) || (maxSide > 0 && shortSide(*f) > maxSide) {
			continue
		}
		picks = append(picks, f)
	}
	if len(picks) == 0 {
		return nil
	}
	return slices.MaxFunc(picks, func(a, b *media.Format) int { return rank(*a, *b) })
}

func hasVideo(f media.Format) bool    { return f.Kind.Has(media.Video) }
func hasAudio(f media.Format) bool    { return f.Kind.Has(media.Audio) }
func isAudioOnly(f media.Format) bool { return f.Kind == media.Audio }
func isMuxed(f media.Format) bool     { return f.Kind == media.AV }

// rankVideo：分辨率 > 帧率 > 直链优先于清单 > 码率。
func rankVideo(a, b media.Format) int {
	return cmp.Or(
		cmp.Compare(a.Height, b.Height),
		cmp.Compare(a.FPS, b.FPS),
		cmp.Compare(protoScore(a), protoScore(b)),
		cmp.Compare(a.Bitrate, b.Bitrate),
	)
}

// rankAudio：默认轨 > 非 DRC > AAC > 码率。
// AAC 优先于 Opus：同档码率下音质相当，而 QuickTime 与 Apple 设备不播放 MP4 中的 Opus。
func rankAudio(a, b media.Format) int {
	return cmp.Or(
		cmp.Compare(boolScore(a.Default), boolScore(b.Default)),
		cmp.Compare(boolScore(!strings.HasSuffix(a.ID, "-drc")), boolScore(!strings.HasSuffix(b.ID, "-drc"))),
		cmp.Compare(boolScore(isAAC(a)), boolScore(isAAC(b))),
		cmp.Compare(a.Bitrate, b.Bitrate),
	)
}

func isAAC(f media.Format) bool { return strings.HasPrefix(f.ACodec, "mp4a") }

func protoScore(f media.Format) int {
	if f.Protocol == media.HTTPS {
		return 1
	}
	return 0
}

func boolScore(b bool) int {
	if b {
		return 1
	}
	return 0
}
