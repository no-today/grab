package frame

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

// 流地址被拒时，403 要留在错误链上：cli 凭它判断该换新地址。
func TestRefusedStreamIsRecognizable(t *testing.T) {
	if _, err := download.FFmpegPath(); err != nil {
		t.Skip("no ffmpeg")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusForbidden) }))
	defer srv.Close()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	m := &media.Media{ID: "x", Formats: []media.Format{{ID: "1", Kind: media.Video, Protocol: media.HTTPS, URL: srv.URL}}}
	src, err := Remote(c, m, 320)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	_, grab := src.Grab(t.Context(), []time.Duration{0}, 320, t.TempDir())
	_, scan := src.Scenes(t.Context(), 0, time.Second, SceneOptions{}, t.TempDir())
	_, sample := src.Sample(t.Context(), 0, time.Second, time.Second, 320, t.TempDir())
	for name, err := range map[string]error{"grab": grab, "scenes": scan, "sample": sample} {
		if se, ok := errors.AsType[*httpx.StatusError](err); !ok || se.Status != http.StatusForbidden {
			t.Errorf("%s: %v", name, err)
		}
	}
}
