package screen

import (
	"testing"
	"time"

	"github.com/no-today/grab/internal/subtitle"
)

func TestClean(t *testing.T) {
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	logo := ln("@抖音号 12345", 0.9, 0.95)
	pages := []page{
		{At: sec(0), Lines: []line{logo, ln("第一页：目标", 0.5, 0.5)}},
		{At: sec(1), Lines: []line{logo, ln("第一页: 目标", 0.5, 0.503)}}, // 识别抖动，视为同一画面
		{At: sec(2), Lines: []line{logo, ln("大家好欢迎收看", 0.5, 0.2)}},   // 口播的字幕
		{At: sec(3), Lines: []line{logo, ln("第二页 预算表", 0.5, 0.5)}},
		{At: sec(4), Lines: []line{logo, ln("第二页 预算表", 0.5, 0.5)}},
	}
	speech := []subtitle.Segment{{Start: secs(sec(2)), End: secs(sec(3)), Text: "大家好，欢迎收看。"}}
	got := clean(pages, time.Second, sec(5), speech)
	want := []subtitle.Segment{
		{Start: secs(sec(0)), End: secs(sec(5)), Text: logo.Text}, // 常驻文字列一次
		{Start: secs(sec(0)), End: secs(sec(2)), Text: "第一页：目标"},
		{Start: secs(sec(3)), End: secs(sec(5)), Text: "第二页 预算表"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

// TestSteady 取自抖音实测：叠加的标题原位不动，球衣上的「中国邮政」随人移动，「CHINA」只出现一帧。
func TestSteady(t *testing.T) {
	title := func(dy float64) line { return ln("孙颖莎世乒赛九战全胜", 0.497, 0.780+dy) }
	pages := []page{
		{At: 0, Lines: []line{title(0), ln("中国邮政", 0.4355, 0.1185)}},
		{At: time.Second, Lines: []line{title(0.004), ln("中国邮政", 0.426, 0.1065)}},
		{At: 2 * time.Second, Lines: []line{title(-0.002), ln("CHINA", 0.164, 0.32)}},
	}
	got := steady(pages)
	for i, p := range got {
		if len(p.Lines) != 1 || p.Lines[0].Text != "孙颖莎世乒赛九战全胜" {
			t.Errorf("frame %d: %+v", i, p.Lines)
		}
	}
	// 幻灯片模式（every 为 0）一页只取一帧，不做此判定。
	if segs := clean(pages[2:], 0, 3*time.Second, nil); len(segs) != 1 {
		t.Errorf("slide mode dropped text: %+v", segs)
	}
}

func ln(text string, x, y float64) line { return line{Text: text, X: x, Y: y} }

func TestSimilar(t *testing.T) {
	if s := similar("abcd", "abce"); s != 0.75 {
		t.Errorf("got %v", s)
	}
	if s := similar("", ""); s != 1 {
		t.Errorf("got %v", s)
	}
}

// TestSpokenEnglish：英文幻灯片的字母几乎都能在口播里找到，须按词比较才不误判为口播字幕。
func TestSpokenEnglish(t *testing.T) {
	speech := []subtitle.Segment{{Start: 0, End: secs(60 * time.Second), Text: "so here we can expect a lot more capability across many exams and this is the chart uh basically"}}
	if spoken("Exam results ordered by GPT-3.5 performance", 0, time.Minute, speech) {
		t.Error("slide title judged spoken")
	}
	if !spoken("we can expect a lot more capability", 0, time.Minute, speech) {
		t.Error("caption of the speech not judged spoken")
	}
	if got := units("Hello, 世界你好 GPT-4"); len(got) != 6 || got[1] != "世界" || got[3] != "你好" {
		t.Errorf("units: %q", got)
	}
}
