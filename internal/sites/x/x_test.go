package x

import (
	"encoding/json"
	"testing"

	"github.com/no-today/grab/internal/media"
)

// 期望值取自 node：((id/1e15)*Math.PI).toString(36).replace(/(0+|\.)/g, "")。
func TestToken(t *testing.T) {
	for id, want := range map[string]string{
		"20":                  "6dq1a2xwd93",
		"1585341984679469056": "3uchycv2wqc",
		"1683920951807971329": "42y6zv7ufp",
		"1519480761749016577": "3oll84aviox",
		"1234567890123456789": "2zqic77uqyk",
		"1000000000000000":    "353i5ab8p5f",
	} {
		if got := token(id); got != want {
			t.Errorf("token(%s) = %s, want %s", id, got, want)
		}
	}
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

const video = `{"type":"video","media_url_https":"https://pbs.twimg.com/thumb.jpg","original_info":{"width":1920,"height":1080},
 "video_info":{"duration_millis":9301,"variants":[
  {"content_type":"application/x-mpegURL","url":"https://video.twimg.com/pl/a.m3u8"},
  {"bitrate":256000,"content_type":"video/mp4","url":"https://video.twimg.com/vid/480x270/a.mp4?tag=14"},
  {"bitrate":10368000,"content_type":"video/mp4","url":"https://video.twimg.com/vid/1920x1080/b.mp4?tag=14"}]}}`

const photo = `{"type":"photo","media_url_https":"https://pbs.twimg.com/media/p.jpg","original_info":{"width":800,"height":600}}`

func tweet(items ...string) string {
	list := ""
	for i, it := range items {
		if i > 0 {
			list += ","
		}
		list += it
	}
	return `{"__typename":"Tweet","id_str":"158","created_at":"2022-10-26T18:45:58.000Z",
 "text":"Entering HQ https://t.co/D6","entities":{"media":[{"url":"https://t.co/D6"}]},
 "user":{"name":"Someone","screen_name":"some"},"mediaDetails":[` + list + `]}`
}

func TestSingleVideo(t *testing.T) {
	m, err := fromTweet(decode(t, tweet(video)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "158" || m.Title != "Entering HQ" || m.Author != "Someone" || m.Published.Year() != 2022 {
		t.Errorf("metadata: %+v", m)
	}
	if len(m.Formats) != 3 || m.Formats[2].ID != "mp4-1080" || m.Formats[2].Kind != media.AV || m.Formats[0].Protocol != media.HLS {
		t.Errorf("formats: %+v", m.Formats)
	}
}

func TestMultipleVideosBecomeEntries(t *testing.T) {
	m, err := fromTweet(decode(t, tweet(video, photo, video)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsList() || len(m.Entries) != 2 || m.Entries[1].URL != "https://x.com/some/status/158/video/3" {
		t.Errorf("entries: %+v", m.Entries)
	}
	one, err := fromTweet(decode(t, tweet(video, photo, video)), 3)
	if err != nil || one.ID != "158_3" || len(one.Formats) != 3 {
		t.Errorf("pick 3: %+v %v", one, err)
	}
}

func TestPhotosBecomeImages(t *testing.T) {
	m, err := fromTweet(decode(t, tweet(photo, photo)), 0)
	if err != nil || len(m.Images) != 2 || m.Images[0].URL != "https://pbs.twimg.com/media/p.jpg?name=orig" {
		t.Errorf("images: %+v %v", m, err)
	}
}

func TestFailures(t *testing.T) {
	cases := map[string]media.Code{
		`{"__typename":"TweetTombstone","tombstone":{"text":{"text":"Age-restricted"}}}`: media.ErrLoginRequired,
		tweet(): media.ErrNotFound,
	}
	for in, want := range cases {
		if _, err := fromTweet(decode(t, in), 0); media.CodeOf(err) != want {
			t.Errorf("%.40s: got %v, want %s", in, err, want)
		}
	}
	if _, err := fromTweet(decode(t, tweet(video)), 2); media.CodeOf(err) != media.ErrNotFound {
		t.Errorf("pick out of range: %v", err)
	}
}
