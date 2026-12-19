package asr

import (
	"strings"
	"testing"
	"time"

	"github.com/no-today/grab/internal/subtitle"
)

func TestParseJSON(t *testing.T) {
	raw := `{"result":{"language":"zh"},"transcription":[
		{"offsets":{"from":0,"to":2500},"text":" 大家好。"},
		{"offsets":{"from":2500,"to":2600},"text":"  "},
		{"offsets":{"from":61000,"to":63000},"text":" 今天聊聊健身。"}]}`
	res, err := parseJSON([]byte(raw))
	if err != nil || res.Lang != "zh" || len(res.Segments) != 2 {
		t.Fatalf("got %+v err %v", res, err)
	}
	if s := res.Segments[1]; s.Start.D() != 61*time.Second || s.Text != "今天聊聊健身。" {
		t.Errorf("got %+v", s)
	}
}

func TestCollapse(t *testing.T) {
	loop := "我们" + strings.Repeat("终于", 70) + "到了。"
	segs := []subtitle.Segment{
		{Start: 0, End: 1, Text: loop},
		{Start: 1, End: 2, Text: "哈哈哈哈，对对对。"},
		{Start: 2, End: 3, Text: "谢谢观看"},
		{Start: 3, End: 4, Text: "谢谢观看"},
		{Start: 4, End: 5, Text: "谢谢观看"},
		{Start: 5, End: 6, Text: "下次见"},
	}
	out, fixed := Collapse(segs)
	want := []string{"我们终于到了。", "哈哈哈哈，对对对。", "谢谢观看", "下次见"}
	if len(out) != len(want) {
		t.Fatalf("got %+v", out)
	}
	for i, w := range want {
		if out[i].Text != w {
			t.Errorf("segment %d: got %q want %q", i, out[i].Text, w)
		}
	}
	if out[2].End != 5 || len(fixed) != 2 || fixed[0].Start != 0 || fixed[1].Start != 2 {
		t.Errorf("merged %+v fixed %+v", out[2], fixed)
	}
}

func TestFullWidth(t *testing.T) {
	got := FullWidth([]subtitle.Segment{{Text: "你好, 世界?是的,1,000 个 OK, fine"}})[0].Text
	if want := "你好，世界？是的，1,000 个 OK, fine"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// TestFullWidthAcrossSpace：标点与汉字之间隔着空格（「79%, 海力士」）也算中文语境。
func TestFullWidthAcrossSpace(t *testing.T) {
	got := FullWidth([]subtitle.Segment{{Text: "分别下跌66%和79%, 海力士预计下降63%,SK 也是"}})[0].Text
	if want := "分别下跌66%和79%，海力士预计下降63%,SK 也是"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
