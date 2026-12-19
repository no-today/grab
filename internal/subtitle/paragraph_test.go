package subtitle

import (
	"testing"
	"time"

	"github.com/no-today/grab/internal/media"
)

func seg(from, to int, text string) Segment {
	return Segment{Start: media.Seconds(time.Duration(from) * time.Second), End: media.Seconds(time.Duration(to) * time.Second), Text: text}
}

func TestParagraphs(t *testing.T) {
	got := Paragraphs([]Segment{
		seg(0, 3, "不是坐着"),
		seg(3, 6, "不是站着，"),
		seg(6, 22, "而是躺着。"),
		seg(22, 25, "第二段"),
		seg(25, 28, "OK."),
		seg(28, 30, "go on"),
	})
	want := []Segment{seg(0, 22, "不是坐着不是站着，而是躺着。"), seg(22, 30, "第二段 OK. go on")}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i], want[i])
		}
	}
	long := make([]Segment, 0, 30)
	for i := range 30 {
		long = append(long, seg(i*3, i*3+3, "no punctuation here"))
	}
	for _, p := range Paragraphs(long) {
		if d := p.End.D() - p.Start.D(); d > paraMax+3*time.Second {
			t.Errorf("paragraph spans %v", d)
		}
	}
}

// 影视对白的中文字幕不写标点：保留换行断句，停顿处断段，段间空行。
func TestParagraphsKeepUnpunctuatedLines(t *testing.T) {
	got := Text(Paragraphs([]Segment{
		seg(0, 2, "你们是不是欺负他来着？"), seg(2, 4, "过来 跟我睡吧"), seg(4, 5, "够横的你"), seg(5, 7, "小癞子 睡和尚被窝里去"),
		seg(13, 15, "外面冷极啦"), seg(15, 17, "OK"),
	}), true)
	want := "[00:00:00] 你们是不是欺负他来着？\n过来 跟我睡吧\n够横的你\n小癞子 睡和尚被窝里去\n\n[00:00:13] 外面冷极啦\nOK\n"
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestJoinSpacing(t *testing.T) {
	for _, c := range [][3]string{{"不是站着，", "而是", "不是站着，而是"}, {"café", "école", "café école"}, {"나는", "간다", "나는 간다"}, {"用", "Go", "用 Go"}} {
		if got := join(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q", c[0], c[1], got)
		}
	}
}

func TestQuiet(t *testing.T) {
	segs := []Segment{seg(25, 30, "a"), seg(31, 35, "b"), seg(70, 75, "c")}
	got := Quiet(segs, 100*time.Second)
	want := []Span{{0, sec(25)}, {sec(35), sec(70)}, {sec(75), sec(100)}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i], want[i])
		}
	}
	if p := Paragraphs(segs); len(p) != 2 {
		t.Errorf("paragraph crossed a quiet span: %+v", p)
	}
}

func sec(n int) media.Seconds { return media.Seconds(time.Duration(n) * time.Second) }
