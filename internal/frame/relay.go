// frame 模块的本地转发：ffmpeg 不认 grab 的 Cookie 罐、代理与重试，且部分站点（YouTube）对无界 Range 限速。
// relay 在 127.0.0.1 上替 ffmpeg 取数：把它的 Range 请求经 httpx 按 4 MiB 分片向上游请求，再连续写回。
package frame

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/no-today/grab/internal/httpx"
)

const piece = 4 << 20

// startRelay 启动转发，返回供 ffmpeg 读取的本地地址与转发器（关闭、读取上游错误）。
func startRelay(c *httpx.Client, upstream string, header map[string]string) (string, *relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	r := &relay{c: c, url: upstream, header: header}
	r.srv = &http.Server{Handler: r}
	go r.srv.Serve(ln)
	return "http://" + ln.Addr().String() + "/video", r, nil
}

type relay struct {
	c       *httpx.Client
	url     string
	header  map[string]string
	srv     *http.Server
	lastErr atomic.Pointer[error] // 最近一次上游失败；ffmpeg 只报 5XX，报错时据此说明原因
}

func (r *relay) close() { r.srv.Close() }

// failure 返回最近一次上游失败，没有则为 nil。
func (r *relay) failure() error {
	if p := r.lastErr.Load(); p != nil {
		return *p
	}
	return nil
}

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	start, end := parseRange(req.Header.Get("Range"))
	first, err := r.fetch(req.Context(), start, pieceEnd(start, end))
	if err != nil {
		if req.Context().Err() == nil {
			r.lastErr.Store(&err)
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer first.Body.Close()
	total := totalOf(first.Header.Get("Content-Range"))
	if first.StatusCode != http.StatusPartialContent || total < 0 {
		// 上游不支持 Range：原样转发整个文件。
		w.Header().Set("Content-Type", first.Header.Get("Content-Type"))
		if first.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(first.ContentLength, 10))
		}
		w.WriteHeader(first.StatusCode)
		io.Copy(w, first.Body)
		return
	}
	if end < 0 || end >= total {
		end = total - 1
	}
	h := w.Header()
	h.Set("Content-Type", first.Header.Get("Content-Type"))
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	if _, err := io.Copy(w, first.Body); err != nil {
		return // ffmpeg 定位到别处时会断开连接
	}
	for off := pieceEnd(start, end) + 1; off <= end; off = pieceEnd(off, end) + 1 {
		resp, err := r.fetch(req.Context(), off, pieceEnd(off, end))
		if err != nil {
			return
		}
		_, err = io.Copy(w, resp.Body)
		resp.Body.Close()
		if err != nil {
			return
		}
	}
}

func (r *relay) fetch(ctx context.Context, from, to int64) (*http.Response, error) {
	h := make(map[string]string, len(r.header)+1)
	for k, v := range r.header {
		h[k] = v
	}
	h["Range"] = fmt.Sprintf("bytes=%d-%d", from, to)
	return r.c.Send(ctx, httpx.Req{URL: r.url, Header: h})
}

// pieceEnd 是从 from 起一个分片的末字节，不超过 end（end < 0 表示到文件尾，由上游截断）。
func pieceEnd(from, end int64) int64 {
	e := from + piece - 1
	if end >= 0 && end < e {
		return end
	}
	return e
}

// parseRange 读取 "bytes=S-" 或 "bytes=S-E"；没有或无法识别时从头到尾（end 为 -1）。
func parseRange(v string) (int64, int64) {
	spec, ok := strings.CutPrefix(v, "bytes=")
	if !ok {
		return 0, -1
	}
	a, b, _ := strings.Cut(spec, "-")
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil {
		return 0, -1
	}
	end, err := strconv.ParseInt(b, 10, 64)
	if err != nil {
		end = -1
	}
	return start, end
}

// totalOf 读取 Content-Range 的总长；未知返回 -1。
func totalOf(cr string) int64 {
	i := strings.LastIndexByte(cr, '/')
	if i < 0 {
		return -1
	}
	n, err := strconv.ParseInt(cr[i+1:], 10, 64)
	if err != nil {
		return -1
	}
	return n
}
