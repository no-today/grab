package tiktok

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestSolveWAF(t *testing.T) {
	prefix := []byte("seed")
	sum := sha256.Sum256(append(append([]byte{}, prefix...), "4242"...))
	ch, _ := json.Marshal(map[string]any{"v": map[string]any{
		"a": base64.StdEncoding.EncodeToString(prefix), "c": base64.StdEncoding.EncodeToString(sum[:]),
	}})
	page := fmt.Sprintf(`<p id="wci" class="_wafchallengeid"></p><p id="cs" class="%s"></p>`,
		base64.RawStdEncoding.EncodeToString(ch))
	name, value, err := solveWAF(page)
	if err != nil || name != "_wafchallengeid" {
		t.Fatalf("name=%q err=%v", name, err)
	}
	raw, _ := base64.StdEncoding.DecodeString(value)
	var got map[string]any
	json.Unmarshal(raw, &got)
	if got["d"] != base64.StdEncoding.EncodeToString([]byte("4242")) {
		t.Errorf("d = %v", got["d"])
	}
}

func TestStatusPage(t *testing.T) {
	for raw, want := range map[string]media.Code{
		"https://www.tiktok.com/@u/video/1":      "",
		"https://www.tiktok.com/status?status=7": media.ErrGeoBlocked,
		"https://www.tiktok.com/status?status=2": media.ErrRateLimited,
	} {
		u, _ := url.Parse(raw)
		if got := media.CodeOf(statusPage(u)); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

func TestFromItem(t *testing.T) {
	item := map[string]any{"id": "1", "desc": "hi", "author": map[string]any{"uniqueId": "u"},
		"video": map[string]any{"bitrateInfo": []any{map[string]any{
			"GearName": "normal_1080_0", "CodecType": "h265_hvc1", "Bitrate": float64(900000),
			"PlayAddr": map[string]any{"UrlList": []any{"https://a/1", "https://a/2"}, "Height": float64(1080)},
		}}}}
	m, err := fromItem(item)
	if err != nil || len(m.Formats) != 1 || m.Formats[0].URL != "https://a/2" || m.Formats[0].VCodec != "hvc1" {
		t.Fatalf("m=%+v err=%v", m, err)
	}
}
