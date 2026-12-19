package youtube

import (
	"net/url"
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestVideoID(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1": "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ":                    "dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ":        "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=short":           "",
		"https://www.youtube.com/@name":                   "",
	} {
		u, _ := url.Parse(raw)
		if got := videoID(u); got != want {
			t.Errorf("%s: got %q want %q", raw, got, want)
		}
	}
}

func TestParseAndSolve(t *testing.T) {
	sd := map[string]any{"adaptiveFormats": []any{
		map[string]any{"itag": float64(137), "mimeType": `video/mp4; codecs="avc1.640028"`, "height": float64(1080),
			"signatureCipher": "s=ENC&sp=sig&url=" + url.QueryEscape("https://r.googlevideo.com/videoplayback?n=NN&x=1")},
		map[string]any{"itag": float64(251), "mimeType": `audio/webm; codecs="opus"`,
			"url": "https://r.googlevideo.com/videoplayback?n=NN", "audioTrack": map[string]any{"id": "en.4", "audioIsDefault": true}},
		map[string]any{"itag": float64(999), "mimeType": `video/mp4; codecs="avc1"`}, // SABR：无地址
	}}
	streams := parseStreams(sd, tvSamsung)
	if len(streams) != 2 {
		t.Fatalf("streams = %d", len(streams))
	}
	fs := applySolutions(streams, map[string]string{"NN": "solved"}, map[string]string{"ENC": "DEC"})
	v, _ := url.Parse(fs[0].URL)
	if v.Query().Get("sig") != "DEC" || v.Query().Get("n") != "solved" || fs[0].Kind != media.Video {
		t.Errorf("video url = %s", fs[0].URL)
	}
	if fs[1].ID != "251-en" || !fs[1].Default || fs[1].Ext != "webm" || fs[1].Kind != media.Audio {
		t.Errorf("audio = %+v", fs[1])
	}
	if got := applySolutions(streams, map[string]string{}, map[string]string{"ENC": "DEC"}); len(got) != 0 {
		t.Errorf("unsolved n must drop streams, kept %d", len(got))
	}
}

// 没有 JS 运行时：待解密的流被略过，且不挡住后到的同 itag 免解密流；有运行时则先到者胜。
func TestStreamPoolWithoutRuntime(t *testing.T) {
	locked := stream{Format: media.Format{ID: "137", Note: "tv"}, n: "x"}
	free := stream{Format: media.Format{ID: "137", Note: "visionos"}}
	for canSolve, want := range map[bool]string{false: "visionos", true: "tv"} {
		p := streamPool{canSolve: canSolve}
		p.add(locked)
		p.add(free)
		if len(p.streams) != 1 || p.streams[0].Note != want || p.skipped == canSolve {
			t.Errorf("canSolve=%v: got %+v, skipped %v", canSolve, p.streams, p.skipped)
		}
	}
}
