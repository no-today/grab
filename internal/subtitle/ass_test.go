package subtitle

import (
	"testing"
	"time"

	"github.com/no-today/grab/internal/media"
)

func TestParseASS(t *testing.T) {
	const body = "[Script Info]\r\nTitle: x\r\n\r\n[V4+ Styles]\r\nFormat: Name, Fontname\r\nStyle: Default,Arial\r\n\r\n" + `[Events]
Format: Layer, Start, End, Style, Actor, MarginL, MarginR, MarginV, Effect, Text
Comment: 0,0:00:00.00,0:00:09.00,Default,,0,0,0,,not shown
Dialogue: 0,0:00:05.50,0:00:07.00,Default,,0,0,0,,{\blur3}第二句, 带逗号{\r}
Dialogue: 0,0:00:01.00,0:00:03.25,Default,,0,0,0,,第一句\N{\fs10}The first line
Dialogue: 1,0:00:01.00,0:00:03.25,Default,,0,0,0,,{\bord0}第一句
Dialogue: 0,0:00:01.00,0:00:02.00,OP,,0,0,0,fx,{\k20}歌
Dialogue: 0,0:00:01.00,0:00:02.00,ED,,0,0,0,,{\p1\pos(1,2)}m 0 0 b -4 3
Dialogue: 0,0:00:01.00,0:00:02.00,ED,,0,0,0,,{\pos(171,456)}未
Dialogue: 0,0:00:08.00,0:00:09.00,Default,,0,0,0,,诶
Dialogue: 0,0:00:20.00,0:00:21.00,Default,,0,0,0,,第一句
`
	got, err := Parse(body, "ass")
	if err != nil {
		t.Fatal(err)
	}
	s := func(ms int) media.Seconds { return media.Seconds(time.Duration(ms) * time.Millisecond) }
	want := []Segment{
		{s(1000), s(3250), "第一句"}, {s(1000), s(3250), "The first line"}, {s(5500), s(7000), "第二句, 带逗号"},
		{s(8000), s(9000), "诶"}, {s(20000), s(21000), "第一句"},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}
