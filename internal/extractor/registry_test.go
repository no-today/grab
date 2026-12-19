package extractor

import "testing"

func TestParseURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"youtu.be/abc": true, "https://www.bilibili.com/video/BV1": true, "http://localhost:8080/v.mp4": true,
		"http://[::1]/v": true, "192.168.1.2/v.mp4": true,
		"@karpathy": false, "karpathy": false, "ftp://a.com/x": false,
	} {
		if _, err := ParseURL(raw); (err == nil) != ok {
			t.Errorf("%q: err=%v", raw, err)
		}
	}
}

func TestParseURLUnescapesShell(t *testing.T) {
	for raw, want := range map[string]string{
		`https://www.youtube.com/watch\?v\=nxLHaH0Xul8\&t\=10`: "https://www.youtube.com/watch?v=nxLHaH0Xul8&t=10",
		`https\://youtu.be/abc\#x`:                             "https://youtu.be/abc#x",
		"https://a.com/v?sig=a%5Cb":                            "https://a.com/v?sig=a%5Cb",
	} {
		u, err := ParseURL(raw)
		if err != nil || u.String() != want {
			t.Errorf("%q: got %v, err=%v, want %s", raw, u, err, want)
		}
	}
}
