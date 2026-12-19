package frame

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

func TestPick(t *testing.T) {
	fs := []media.Format{
		{ID: "audio", Kind: media.Audio, URL: "a"},
		{ID: "hls", Kind: media.AV, Protocol: media.HLS, URL: "h", Width: 1280, Height: 720},
		{ID: "1080", Kind: media.Video, Protocol: media.HTTPS, URL: "v", Width: 1920, Height: 1080, VCodec: "avc1"},
		{ID: "720vp9", Kind: media.Video, Protocol: media.HTTPS, URL: "v", Width: 1280, Height: 720, VCodec: "vp9"},
		{ID: "720avc", Kind: media.Video, Protocol: media.HTTPS, URL: "v", Width: 1280, Height: 720, VCodec: "avc1"},
		{ID: "360", Kind: media.AV, Protocol: media.HTTPS, URL: "v", Width: 640, Height: 360},
	}
	for size, want := range map[int]string{1024: "720avc", 500: "360", 4000: "1080"} {
		if f, _ := pick(fs, size); f.ID != want {
			t.Errorf("size %d: got %s want %s", size, f.ID, want)
		}
	}
	if _, ok := pick(fs[:1], 1024); ok {
		t.Error("audio only: want no pick")
	}
}

func TestParseRange(t *testing.T) {
	for in, want := range map[string][2]int64{"": {0, -1}, "bytes=100-": {100, -1}, "bytes=5-9": {5, 9}, "junk": {0, -1}} {
		if s, e := parseRange(in); s != want[0] || e != want[1] {
			t.Errorf("%q: got %d-%d", in, s, e)
		}
	}
}

// TestRelay：上游只接受有界 Range，relay 把无界请求拆成分片并连续写回。
func TestRelay(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789"), piece/5) // 两个分片
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, e := parseRange(r.Header.Get("Range"))
		if e < 0 || e-s+1 > piece {
			http.Error(w, "unbounded", http.StatusBadRequest)
			return
		}
		e = min(e, int64(len(body))-1)
		w.Header().Set("Content-Range", "bytes "+itoa(s)+"-"+itoa(e)+"/"+itoa(int64(len(body))))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(body[s : e+1])
	}))
	defer up.Close()
	c, _ := httpx.New(httpx.Options{})
	addr, r, err := startRelay(c, up.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	req, _ := http.NewRequest("GET", addr, nil)
	req.Header.Set("Range", "bytes=7-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 206 || !bytes.Equal(got, body[7:]) {
		t.Fatalf("status %d, %d bytes, want %d", resp.StatusCode, len(got), len(body)-7)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestGrid(t *testing.T) {
	dir := t.TempDir()
	var shots []Shot
	for i := range 5 {
		p := filepath.Join(dir, itoa(int64(i))+".jpg")
		f, _ := os.Create(p)
		jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 160, 90)), nil)
		f.Close()
		shots = append(shots, Shot{At: time.Duration(i) * time.Minute, Path: p})
	}
	w, h, err := Grid(shots, 3, filepath.Join(dir, "grid.jpg"))
	if err != nil || w != 3*160+2*CellGap || h != 2*90+CellGap {
		t.Fatalf("got %dx%d err %v", w, h, err)
	}
}

func TestStamp(t *testing.T) {
	if s := Stamp(39*time.Minute + 48*time.Second); s != "00:39:48" {
		t.Error(s)
	}
	if s := Stamp(1500 * time.Millisecond); s != "00:00:01.500" {
		t.Error(s)
	}
}

func TestSample(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "v.mp4")
	if out, err := exec.Command(bin, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=10", "-pix_fmt", "yuv420p", video).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	src, err := Local(context.Background(), video)
	if err != nil {
		t.Fatal(err)
	}
	shots, err := src.Sample(context.Background(), 2*time.Second, 6*time.Second, 2*time.Second, 160, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(shots) != 2 || shots[1].At != 4*time.Second || shots[0].W != 160 {
		t.Fatalf("got %+v", shots)
	}
}
