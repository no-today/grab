package subtitle

import (
	"strings"
	"testing"
	"time"
)

// YouTube 自动字幕：每条重复上一行，并带逐词时间标签。
const rollingVTT = `WEBVTT
Kind: captions
Language: en

00:00:00.320 --> 00:00:02.110 align:start position:0%
we're<00:00:00.640><c> no</c><00:00:00.880><c> strangers</c>

00:00:02.110 --> 00:00:02.120 align:start position:0%
we're no strangers
 

00:00:02.120 --> 00:00:04.500 align:start position:0%
we're no strangers
to<00:00:02.500><c> love</c> &amp; rules
`

func TestParseRollingVTT(t *testing.T) {
	segs, err := Parse(rollingVTT, "vtt")
	if err != nil {
		t.Fatal(err)
	}
	got := Text(segs, true)
	want := "[00:00:00] we're no strangers\n[00:00:02] to love & rules\n"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestParseSRTAndHours(t *testing.T) {
	segs, _ := Parse("1\r\n01:02:03,250 --> 01:02:04,000\r\n你好\r\n\r\n", "srt")
	if len(segs) != 1 || segs[0].Start.D() != time.Hour+2*time.Minute+3250*time.Millisecond || segs[0].Text != "你好" {
		t.Fatalf("got %+v", segs)
	}
}

func TestBCCToSRT(t *testing.T) {
	segs, err := Parse(`{"body":[{"from":1.5,"to":3725.25,"content":"你好"}]}`, "bcc")
	got := SRT(segs)
	if err != nil || got != "1\n00:00:01,500 --> 01:02:05,250\n你好\n\n" {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := Parse("x", "sub"); err == nil || !strings.Contains(err.Error(), "sub") {
		t.Error("unknown format accepted")
	}
}

func TestDropSounds(t *testing.T) {
	segs := []Segment{
		{Text: "*music*"}, {Text: "[Music]"}, {Text: "(upbeat music)"}, {Text: "（音乐）"}, {Text: "【掌声】 [笑声]"},
		{Text: "♪ ♪"}, {Text: "[BLANK_AUDIO]"},
		{Text: "♪ never gonna give you up ♪"}, {Text: "[Music] so today we"}, {Text: "大家好"},
	}
	got := DropSounds(segs)
	if len(got) != 3 || got[0].Text != "♪ never gonna give you up ♪" || got[2].Text != "大家好" {
		t.Errorf("got %+v", got)
	}
}
