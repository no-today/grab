package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/no-today/grab/internal/media"
)

// 语义明确的 4xx 带分类，其余 4xx 不分类，重试耗尽的 5xx 归为 network；三者的 *StatusError 都留在错误链上。
func TestStatusClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			w.WriteHeader(http.StatusNotFound)
		case "/slow":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/down":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]media.Code{"/gone": media.ErrNotFound, "/slow": media.ErrRateLimited, "/deny": "", "/down": media.ErrNetwork} {
		_, err := c.Send(context.Background(), Req{URL: srv.URL + path})
		if got := media.CodeOf(err); got != want {
			t.Errorf("%s: code %q, want %q", path, got, want)
		}
		if _, ok := errors.AsType[*StatusError](err); !ok {
			t.Errorf("%s: StatusError lost from chain: %v", path, err)
		}
	}
}
