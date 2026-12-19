package matroska

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// el 编码一个元素，长度固定用 8 字节；内容为整数时按大端 8 字节写入。
func el(id int64, parts ...any) []byte {
	var body []byte
	for _, p := range parts {
		switch v := p.(type) {
		case []byte:
			body = append(body, v...)
		case string:
			body = append(body, v...)
		case int:
			body = binary.BigEndian.AppendUint64(body, uint64(v))
		}
	}
	raw := bytes.TrimLeft(binary.BigEndian.AppendUint64(nil, uint64(id)), "\x00")
	return append(binary.BigEndian.AppendUint64(raw, 1<<56|uint64(len(body))), body...)
}

func deflate(s string) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.Bytes()
}

// movie 造一个两簇的文件：轨 2 为图片轨，轨 3 为文字轨，索引在文件末尾，经 SeekHead 找到。
func movie(encodings []byte, payload func(string) []byte, frames string, exact bool) []byte {
	seek := func(id, at int) []byte {
		return el(idSeek, el(idSeekID, bytes.TrimLeft(binary.BigEndian.AppendUint64(nil, uint64(id)), "\x00")), el(idSeekPos, at))
	}
	group := func(text string, dur int) []byte {
		return el(idBlockGroup, el(idBlock, []byte{0x83, 0, 0, 0}, payload(text)), el(idDuration, dur))
	}
	info := el(idInfo, el(idScale, 1000000))
	tracks := el(idTracks,
		el(idTrack, el(idTrackNumber, 1), el(idTrackType, 1)),
		el(idTrack, el(idTrackNumber, 2), el(idTrackType, 17)),
		el(idTrack, el(idTrackNumber, 3), el(idTrackUID, 77), el(idTrackType, 17), encodings))
	video := el(0xA3, make([]byte, 9000))
	c1 := el(idCluster, video, group("第一句", 1500))
	c2 := el(idCluster, group("second", 2000), video)
	tags := el(idTags, el(idTag, el(idTargets, el(idTagTrackUID, 77)), el(idSimpleTag, el(idTagName, "NUMBER_OF_FRAMES"), el(idTagString, frames))))
	cue := func(at, cluster, rel int) []byte {
		pos := [][]byte{el(idCueTrack, 3), el(idCueCluster, cluster)}
		if exact {
			pos = append(pos, el(idCueRelative, rel))
		}
		return el(idCuePoint, el(idCueTime, at), el(idCuePos, bytes.Join(pos, nil)))
	}
	headLen := len(el(idSeekHead, seek(idCues, 0), seek(idTags, 0)))
	at1 := headLen + len(info) + len(tracks)
	at2 := at1 + len(c1)
	atTags := at2 + len(c2)
	atCues := atTags + len(tags)
	return bytes.Join([][]byte{
		el(idEBML),
		el(idSegment, el(idSeekHead, seek(idCues, atCues), seek(idTags, atTags)), info, tracks, c1, c2, tags,
			el(idCues, cue(1000, at1, len(video)), cue(61000, at2, 0))),
	}, nil)
}

func TestSubtitle(t *testing.T) {
	plain := func(s string) []byte { return []byte(s) }
	want := []Cue{{time.Second, 2500 * time.Millisecond, "第一句"}, {61 * time.Second, 63 * time.Second, "second"}}
	zlibbed := el(idEncodings, el(idEncoding, el(idCompression, el(idAlgo, 0))))
	for name, file := range map[string][]byte{
		"plain":         movie(nil, plain, "2", true),
		"no statistics": movie(nil, plain, "", true),
		"zlib":          movie(zlibbed, deflate, "2", true),
	} {
		var calls atomic.Int64
		got, err := Subtitle(context.Background(), bytes.NewReader(file), 1, func(_, _ int) { calls.Add(1) })
		if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] || calls.Load() != 2 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	stripped := el(idEncodings, el(idEncoding, el(idCompression, el(idAlgo, 3), el(idSettings, "> "))))
	if got, err := Subtitle(context.Background(), bytes.NewReader(movie(stripped, plain, "2", true)), 1, nil); err != nil || got[1].Text != "> second" {
		t.Errorf("stripped prefix: %+v, %v", got, err)
	}
	// 索引取不全时不给残缺结果。
	whole := movie(nil, plain, "2", true)
	for name, c := range map[string]struct {
		file  []byte
		track int
	}{
		"fewer cues than lines": {movie(nil, plain, "3", true), 1},
		"no exact position":     {movie(nil, plain, "2", false), 1},
		"track not indexed":     {whole, 0},
		"no such track":         {whole, 5},
		"not mkv":               {[]byte("RIFF....AVI "), 0},
		"cut short":             {whole[:len(whole)-40], 1},
		"empty":                 {nil, 0},
	} {
		if got, err := Subtitle(context.Background(), bytes.NewReader(c.file), c.track, nil); !errors.Is(err, ErrNoIndex) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
