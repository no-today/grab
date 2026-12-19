package extractor

import (
	"testing"
	"time"
)

func TestDescriptionChapters(t *testing.T) {
	desc := "本期内容\n00:00 开场\n(1:30) 环境搭建\n12:05 - Writing tests\n1:02:03 总结\n链接 https://x.y"
	got := DescriptionChapters(desc, 2*time.Hour)
	if len(got) != 4 || got[1].Title != "环境搭建" || got[2].Title != "Writing tests" || got[3].Start.D() != time.Hour+2*time.Minute+3*time.Second {
		t.Fatalf("got %+v", got)
	}
	for name, d := range map[string]string{
		"not from zero":  "1:00 a\n2:00 b",
		"single line":    "0:00 only",
		"not increasing": "0:00 a\n5:00 b\n3:00 c",
		"past the end":   "0:00 a\n3:00:00 b",
	} {
		if got := DescriptionChapters(d, time.Hour); got != nil {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}
