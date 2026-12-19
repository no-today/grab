package download

import (
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestPickSubtitles(t *testing.T) {
	subs := []media.Subtitle{
		{Lang: "en", Auto: true, URL: "en-auto"},
		{Lang: "en", URL: "en"},
		{Lang: "zh-Hans", URL: "zh-Hans"},
		{Lang: "ja", URL: "ja"},
	}
	urls := func(ss []media.Subtitle) (out []string) {
		for _, s := range ss {
			out = append(out, s.URL)
		}
		return
	}
	for _, c := range []struct {
		langs []string
		want  []string
	}{
		{[]string{"en"}, []string{"en"}},                  // 人工轨优先
		{[]string{"zh", "ja"}, []string{"zh-Hans", "ja"}}, // 前缀匹配
		{[]string{"fr"}, nil},
		{[]string{"all"}, []string{"en-auto", "en", "zh-Hans", "ja"}},
	} {
		got := urls(PickSubtitles(subs, c.langs))
		if len(got) != len(c.want) {
			t.Errorf("%v: got %v want %v", c.langs, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%v: got %v want %v", c.langs, got, c.want)
			}
		}
	}
}
