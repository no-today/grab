package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/no-today/grab/internal/media"
)

// dropping 建立一个前 n 次请求不作应答就断开连接的服务器。
func dropping(t *testing.T, n int32) *httptest.Server {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) > n {
			w.Write([]byte("ok"))
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDroppedConnectionIsRetried(t *testing.T) {
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Text(t.Context(), Req{URL: dropping(t, 2).URL}); err != nil || got != "ok" {
		t.Errorf("got %q, err %v", got, err)
	}
	_, err = c.Text(t.Context(), Req{URL: dropping(t, 99).URL + "/v?ip=1.2.3.4&sig=SECRET"})
	if media.CodeOf(err) != media.ErrNetwork {
		t.Errorf("err = %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error shows the signed link: %v", err)
	}
}
