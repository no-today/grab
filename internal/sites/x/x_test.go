package x

import (
	"encoding/json"
	"testing"

	"github.com/no-today/grab/internal/media"
)

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

const video = `{"type":"video","url":"https://t.co/D6","media_url_https":"https://pbs.twimg.com/thumb.jpg","original_info":{"width":1920,"height":1080},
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
	return `{"__typename":"Tweet","core":{"user_results":{"result":{"legacy":{"name":"Someone","screen_name":"some"}}}},
 "legacy":{"id_str":"158","created_at":"Wed Oct 26 18:45:58 +0000 2022","full_text":"Q&amp;A https://t.co/D6",
 "extended_entities":{"media":[` + list + `]}}}`
}

func TestSingleVideo(t *testing.T) {
	m, err := fromTweet(decode(t, tweet(video)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "158" || m.Title != "Q&A" || m.Author != "Someone" || m.Published.Year() != 2022 {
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
	if _, err := fromTweet(decode(t, tweet()), 0); media.CodeOf(err) != media.ErrNotFound {
		t.Errorf("no media: %v", err)
	}
	if _, err := fromTweet(decode(t, tweet(video)), 2); media.CodeOf(err) != media.ErrNotFound {
		t.Errorf("pick out of range: %v", err)
	}
}

func TestUnwrap(t *testing.T) {
	for in, want := range map[string]media.Code{
		`{"data":{"tweetResult":{"result":` + tweet(video) + `}}}`:                                                     "",
		`{"data":{"tweetResult":{"result":{"__typename":"TweetWithVisibilityResults","tweet":` + tweet(video) + `}}}}`: "",
		`{"data":{"tweetResult":{}}}`: media.ErrNotFound,
		`{"data":{"tweetResult":{"result":{"__typename":"TweetUnavailable","reason":"NsfwLoggedOut"}}}}`: media.ErrLoginRequired,
		`{"data":{"tweetResult":{"result":{"__typename":"TweetUnavailable","reason":"Suspended"}}}}`:     media.ErrNotFound,
		`{"data":{"tweetResult":{"result":{"__typename":"TweetTombstone"}}}}`:                            media.ErrLoginRequired,
		`{"errors":[{"message":"features cannot be null"}]}`:                                             media.ErrChanged,
	} {
		tw, err := unwrap(decode(t, in))
		if media.CodeOf(err) != want {
			t.Errorf("%.80s: got %v, want %q", in, err, want)
		}
		if want == "" {
			if m, err := fromTweet(tw, 0); err != nil || m.ID != "158" {
				t.Errorf("%.80s: %+v %v", in, m, err)
			}
		}
	}
}
