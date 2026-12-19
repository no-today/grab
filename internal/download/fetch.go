// download 模块的 HTTPS 直链取流器。
// 探测 Range 支持后按固定分段并发写入同一文件，每段完成即记入断点；不支持 Range 时顺序流式写入。
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/no-today/grab/internal/httpx"
)

// chunkSize 取 10 MiB：YouTube 对单次超过约 10 MiB 的 Range 请求限速，对无 Range 请求挂起。
// stallTimeout 内无字节到达即放弃本次请求并重试该段。
const (
	chunkSize    = 10 << 20
	chunkRetries = 4
	copyBuffer   = 256 << 10
	stallTimeout = 20 * time.Second
)

type fetcher struct {
	http        *httpx.Client
	connections int
	progress    func(done, total int64)
}

// file 把 url 下载到 dst。支持 Range 时按 key 续传 dst 中已完成的分段；不支持时从头流式写入。
func (f *fetcher) file(ctx context.Context, url string, header map[string]string, dst, key string) error {
	size, ranged, err := f.probe(ctx, url, header)
	if err != nil {
		return err
	}
	if !ranged {
		out, err := os.Create(dst)
		if err != nil {
			return err
		}
		defer out.Close()
		var done atomic.Int64
		return f.stream(ctx, url, header, out, func(n int64) { f.report(done.Add(n), size) })
	}
	state := loadResume(dst, key, size)
	flag := os.O_RDWR | os.O_CREATE
	if len(state.Done) == 0 {
		flag |= os.O_TRUNC
	}
	out, err := os.OpenFile(dst, flag, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := out.Truncate(size); err != nil {
		return err
	}
	var done atomic.Int64
	done.Store(state.bytes(chunkSize))
	report := func(n int64) { f.report(done.Add(n), size) }
	report(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(max(f.connections, 1))
	var pending []int64 // 先定好待取分段：分段完成时 mark 会写 state.Done
	for start := int64(0); start < size; start += chunkSize {
		if !state.Done[start] {
			pending = append(pending, start)
		}
	}
	for _, start := range pending {
		end := min(start+chunkSize, size) - 1
		g.Go(func() error {
			if err := f.chunk(gctx, url, header, out, start, end, report); err != nil {
				return err
			}
			return state.mark(start)
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	state.remove()
	return nil
}

func (f *fetcher) report(done, total int64) {
	if f.progress != nil {
		f.progress(done, total)
	}
}

// probe 以 bytes=0-0 请求获取总长与 Range 支持情况。
func (f *fetcher) probe(ctx context.Context, url string, header map[string]string) (int64, bool, error) {
	resp, err := f.http.Send(ctx, httpx.Req{URL: url, Header: with(header, "Range", "bytes=0-0")})
	if err != nil {
		return 0, false, err
	}
	resp.Body.Close()
	if resp.StatusCode == 206 {
		cr := resp.Header.Get("Content-Range")
		if i := strings.LastIndexByte(cr, '/'); i >= 0 {
			if n, err := strconv.ParseInt(cr[i+1:], 10, 64); err == nil {
				return n, true, nil
			}
		}
	}
	return resp.ContentLength, false, nil
}

func (f *fetcher) stream(ctx context.Context, url string, header map[string]string, out *os.File, report func(int64)) error {
	resp, err := f.http.Send(ctx, httpx.Req{URL: url, Header: header})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.CopyBuffer(&countWriter{w: out, add: report}, resp.Body, make([]byte, copyBuffer))
	return err
}

func (f *fetcher) chunk(ctx context.Context, url string, header map[string]string, out *os.File, start, end int64, report func(int64)) error {
	var last error
	for range chunkRetries {
		n, err := f.chunkOnce(ctx, url, header, out, start, end, report)
		if err == nil {
			return nil
		}
		report(-n) // 重试时撤回本段已计入的进度
		last = fmt.Errorf("bytes %d-%d: %w", start, end, err)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, ok := errors.AsType[*httpx.StatusError](err); ok {
			return last // 4xx 不会因重试而改变
		}
	}
	return last
}

func (f *fetcher) chunkOnce(ctx context.Context, url string, header map[string]string, out *os.File, start, end int64, report func(int64)) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := f.http.Send(ctx, httpx.Req{URL: url, Header: with(header, "Range", fmt.Sprintf("bytes=%d-%d", start, end))})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	watchdog := time.AfterFunc(stallTimeout, cancel)
	defer watchdog.Stop()
	w := &countWriter{w: io.NewOffsetWriter(out, start), add: func(n int64) {
		watchdog.Reset(stallTimeout)
		report(n)
	}}
	want := end - start + 1
	n, err := io.CopyBuffer(w, io.LimitReader(resp.Body, want), make([]byte, copyBuffer))
	if err == nil && n != want {
		err = fmt.Errorf("got %d of %d bytes", n, want)
	}
	return n, err
}

type countWriter struct {
	w   io.Writer
	add func(int64)
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.add(int64(n))
	return n, err
}

func with(h map[string]string, k, v string) map[string]string {
	out := make(map[string]string, len(h)+1)
	for a, b := range h {
		out[a] = b
	}
	out[k] = v
	return out
}
