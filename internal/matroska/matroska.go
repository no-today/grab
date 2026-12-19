// matroska 模块：凭 mkv 自带的索引（Cues）直接取出一条文字字幕轨。
// 字幕散布在整部片子里，顺序读取要读完全部音视频；索引记着每条的位置，只读几 MB 即可，网络盘上的大文件尤其需要。
// 索引缺失或不完整时返回 ErrNoIndex，由 download 改用 ffmpeg 顺序读取。
package matroska

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"strconv"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// ErrNoIndex 表示不能只凭索引取全这条字幕轨。
var ErrNoIndex = errors.New("no complete subtitle index")

// Cue 是一条字幕。Text 为轨内原文：SRT 轨是正文，ASS 轨是不含时间的字段行。
type Cue struct {
	Start, End time.Duration
	Text       string
}

const (
	head      = 1 << 20  // 首次读取量，通常已含轨道表
	maxTable  = 64 << 20 // 索引与标签的上限，防止损坏的长度字段耗尽内存
	blockRead = 4 << 10  // 一条字幕通常远小于此
	parallel  = 32       // 同时进行的读取，抵消网络盘的往返延迟
)

// 用到的元素 ID。
const (
	idEBML        = 0x1A45DFA3
	idSegment     = 0x18538067
	idSeekHead    = 0x114D9B74
	idSeek        = 0x4DBB
	idSeekID      = 0x53AB
	idSeekPos     = 0x53AC
	idInfo        = 0x1549A966
	idScale       = 0x2AD7B1
	idTracks      = 0x1654AE6B
	idTrack       = 0xAE
	idTrackNumber = 0xD7
	idTrackUID    = 0x73C5
	idTrackType   = 0x83
	idEncodings   = 0x6D80
	idEncoding    = 0x6240
	idCompression = 0x5034
	idAlgo        = 0x4254
	idSettings    = 0x4255
	idEncryption  = 0x5035
	idCues        = 0x1C53BB6B
	idCuePoint    = 0xBB
	idCueTime     = 0xB3
	idCuePos      = 0xB7
	idCueTrack    = 0xF7
	idCueCluster  = 0xF1
	idCueRelative = 0xF0
	idCluster     = 0x1F43B675
	idBlockGroup  = 0xA0
	idBlock       = 0xA1
	idDuration    = 0x9B
	idTags        = 0x1254C367
	idTag         = 0x7373
	idTargets     = 0x63C0
	idTagTrackUID = 0x63C5
	idSimpleTag   = 0x67C8
	idTagName     = 0x45A3
	idTagString   = 0x4487

	typeSubtitle = 17
)

type track struct {
	number, uid int64
	algo        int64 // 压缩方式：-1 无，0 zlib，3 去除公共前缀
	prefix      []byte
}

// Subtitle 取出文件中第 n 条字幕轨（从 0 起，图片轨也计数）。progress 报告已取与总条数，会被并发调用，可为空。
func Subtitle(ctx context.Context, r io.ReaderAt, n int, progress func(done, total int)) ([]Cue, error) {
	f, err := open(r)
	if err != nil {
		return nil, err
	}
	t, err := f.subtitleTrack(n)
	if err != nil {
		return nil, err
	}
	points, err := f.points(t)
	if err != nil {
		return nil, err
	}
	out := make([]Cue, len(points))
	var done atomic.Int64
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for i, p := range points {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			c, err := f.cue(t, p)
			if err != nil {
				return err
			}
			out[i] = c
			if progress != nil {
				progress(int(done.Add(1)), len(points))
			}
			return nil
		})
	}
	return out, g.Wait()
}

type file struct {
	r     io.ReaderAt
	base  int64           // Segment 数据起点，索引中的位置都相对它
	at    map[int64]int64 // 顶层元素 ID → 相对位置
	scale int64           // 时间单位，纳秒
}

func open(r io.ReaderAt) (*file, error) {
	b, err := read(r, 0, head)
	if err != nil {
		return nil, err
	}
	first, ok := parse(b)
	if !ok || first.id != idEBML || first.end() > len(b) {
		return nil, ErrNoIndex
	}
	seg, ok := parse(b[first.end():])
	if !ok || seg.id != idSegment {
		return nil, ErrNoIndex
	}
	f := &file{r: r, base: int64(first.end() + seg.header), at: map[int64]int64{}, scale: 1e6}
	// 簇之前的顶层元素直接登记位置，SeekHead 补上文件后部的。
	for pos := int(f.base); pos < len(b); {
		e, ok := parse(b[pos:])
		if !ok || e.id == idCluster {
			break
		}
		f.note(e.id, int64(pos)-f.base)
		if pos+e.end() > len(b) {
			break
		}
		if e.id == idSeekHead {
			f.seekHead(e.body(b[pos:]))
		}
		pos += e.end()
	}
	if info, err := f.element(idInfo); err == nil {
		if s := child(info, idScale); s != nil {
			f.scale = number(s)
		}
	}
	return f, nil
}

func (f *file) note(id, at int64) {
	if _, ok := f.at[id]; !ok {
		f.at[id] = at
	}
}

func (f *file) seekHead(b []byte) {
	each(b, func(id int64, seek []byte) {
		if id == idSeek {
			f.note(number(child(seek, idSeekID)), number(child(seek, idSeekPos)))
		}
	})
}

// element 读出一个顶层元素的内容。
func (f *file) element(id int64) ([]byte, error) {
	at, ok := f.at[id]
	if !ok {
		return nil, ErrNoIndex
	}
	b, err := read(f.r, f.base+at, 16)
	if err != nil {
		return nil, err
	}
	e, ok := parse(b)
	if !ok || e.id != id || e.size > maxTable {
		return nil, ErrNoIndex
	}
	b, err = read(f.r, f.base+at+int64(e.header), e.size)
	if err == nil && len(b) < e.size {
		err = ErrNoIndex
	}
	return b, err
}

func (f *file) subtitleTrack(n int) (track, error) {
	b, err := f.element(idTracks)
	if err != nil {
		return track{}, err
	}
	var found []byte
	each(b, func(id int64, entry []byte) {
		if id == idTrack && number(child(entry, idTrackType)) == typeSubtitle {
			if n == 0 {
				found = entry
			}
			n--
		}
	})
	if found == nil {
		return track{}, ErrNoIndex
	}
	t := track{number: number(child(found, idTrackNumber)), uid: number(child(found, idTrackUID)), algo: -1}
	layers := 0
	each(child(found, idEncodings), func(id int64, enc []byte) {
		if id != idEncoding {
			return
		}
		layers++
		c := child(enc, idCompression)
		t.algo, t.prefix = number(child(c, idAlgo)), child(c, idSettings)
		if child(enc, idEncryption) != nil {
			layers = 2 // 不支持
		}
	})
	if layers > 1 || t.algo != -1 && t.algo != 0 && t.algo != 3 {
		return track{}, ErrNoIndex
	}
	return t, nil
}

type point struct {
	start             time.Duration
	cluster, relative int64
}

// points 列出索引中属于 t 的条目。条数与文件统计不符，或没有记录精确位置，都算不完整。
func (f *file) points(t track) ([]point, error) {
	b, err := f.element(idCues)
	if err != nil {
		return nil, err
	}
	var out []point
	exact := true
	each(b, func(id int64, cue []byte) {
		if id != idCuePoint {
			return
		}
		start := f.ticks(number(child(cue, idCueTime)))
		each(cue, func(id int64, pos []byte) {
			if id != idCuePos || number(child(pos, idCueTrack)) != t.number {
				return
			}
			rel := child(pos, idCueRelative)
			exact = exact && rel != nil
			out = append(out, point{start, number(child(pos, idCueCluster)), number(rel)})
		})
	})
	if want := f.frames(t); len(out) == 0 || !exact || want > 0 && want != len(out) {
		return nil, ErrNoIndex
	}
	return out, nil
}

// frames 取封装工具写下的该轨总条数，未写为 0。
func (f *file) frames(t track) int {
	b, err := f.element(idTags)
	if err != nil {
		return 0
	}
	n := 0
	each(b, func(id int64, tag []byte) {
		if id != idTag || number(child(child(tag, idTargets), idTagTrackUID)) != t.uid {
			return
		}
		each(tag, func(id int64, s []byte) {
			if id == idSimpleTag && string(child(s, idTagName)) == "NUMBER_OF_FRAMES" {
				n, _ = strconv.Atoi(string(bytes.TrimRight(child(s, idTagString), "\x00")))
			}
		})
	})
	return n
}

// cue 读出 p 处的一条字幕。
func (f *file) cue(t track, p point) (Cue, error) {
	at := f.base + p.cluster
	b, err := read(f.r, at, 16)
	if err != nil {
		return Cue{}, err
	}
	e, ok := parse(b)
	if !ok || e.id != idCluster {
		return Cue{}, ErrNoIndex
	}
	at += int64(e.header) + p.relative
	if b, err = read(f.r, at, blockRead); err != nil {
		return Cue{}, err
	}
	// 没有时长的 SimpleBlock 不用于字幕。
	if e, ok = parse(b); !ok || e.id != idBlockGroup || e.size > maxTable {
		return Cue{}, ErrNoIndex
	}
	if e.end() > len(b) {
		if b, err = read(f.r, at, e.end()); err != nil {
			return Cue{}, err
		}
		if len(b) < e.end() {
			return Cue{}, ErrNoIndex
		}
	}
	group := e.body(b)
	block, dur := child(group, idBlock), child(group, idDuration)
	num, n, ok := vint(block, false)
	if !ok || num != t.number || len(block) < n+3 || dur == nil {
		return Cue{}, ErrNoIndex
	}
	data := block[n+3:] // 轨号之后是 2 字节相对时间与 1 字节标志
	switch t.algo {
	case 0:
		z, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return Cue{}, ErrNoIndex
		}
		if data, err = io.ReadAll(io.LimitReader(z, maxTable)); err != nil {
			return Cue{}, ErrNoIndex
		}
	case 3:
		data = append(bytes.Clone(t.prefix), data...)
	}
	return Cue{Start: p.start, End: p.start + f.ticks(number(dur)), Text: string(bytes.TrimRight(data, "\x00"))}, nil
}

func (f *file) ticks(n int64) time.Duration { return time.Duration(n * f.scale) }

// read 读至多 n 字节，到文件尾时返回较短的结果。
func read(r io.ReaderAt, at int64, n int) ([]byte, error) {
	b := make([]byte, n)
	got, err := r.ReadAt(b, at)
	if err == io.EOF {
		err = nil
	}
	return b[:got], err
}
