package download

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-today/grab/internal/httpx"
)

// rangeServer 提供 body 并记录每次 Range 请求。
func rangeServer(t *testing.T, body []byte) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var ranges []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), ranges...) }
}

func TestResume(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), (chunkSize*2+chunkSize/2)/16) // 2.5 段
	for _, c := range []struct {
		name      string
		key       string
		skipFirst bool
	}{
		{"same key skips finished chunk", "k", true},
		{"other key restarts", "other", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, ranges := rangeServer(t, body)
			out := filepath.Join(t.TempDir(), "v.mp4")
			part := out + partSuffix
			// 模拟上次中断：第一段已写好并记入断点，其余为零。
			seed := make([]byte, len(body))
			copy(seed, body[:chunkSize])
			os.WriteFile(part, seed, 0o644)
			st := loadResume(part, "k", int64(len(body)))
			st.mark(0)

			hc, _ := httpx.New(httpx.Options{})
			d := &Downloader{HTTP: hc, Connections: 2}
			if err := d.fetch(context.Background(), srv.URL, nil, out, "video", c.key); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(out)
			if !bytes.Equal(got, body) {
				t.Fatal("content mismatch")
			}
			requested := strings.Join(ranges(), " ")
			if first := strings.Contains(requested, "bytes=0-10485759"); first == c.skipFirst {
				t.Errorf("first chunk requested=%v, ranges %s", first, requested)
			}
			if _, err := os.Stat(part + resumeSuffix); !os.IsNotExist(err) {
				t.Error("resume file left behind")
			}
		})
	}
}

// 中断时已有完成的分段，错误标为 ErrPaused；一段都没完成则不是，无从续传。
func TestPaused(t *testing.T) {
	for _, finished := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		size := int64(chunkSize * 2)
		out := filepath.Join(t.TempDir(), "v.mp4")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rg := r.Header.Get("Range"); rg != "bytes=0-0" && (!finished || !strings.HasPrefix(rg, "bytes=0-")) {
				cancel()
				<-r.Context().Done()
				return
			}
			http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(make([]byte, size)))
		}))
		hc, _ := httpx.New(httpx.Options{})
		err := (&Downloader{HTTP: hc, Connections: 1}).fetch(ctx, srv.URL, nil, out, "video", "k")
		if err == nil || errors.Is(err, ErrPaused) != finished {
			t.Errorf("finished chunk %v: %v", finished, err)
		}
		srv.Close()
		cancel()
	}
}
