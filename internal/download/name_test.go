package download

import (
	"testing"

	"github.com/no-today/grab/internal/media"
)

func TestFileName(t *testing.T) {
	cases := map[string]string{
		"신고가면 인싸\n\n딸 없어서": "신고가면 인싸 딸 없어서 [1]",
		"a/b: c?":          "a／b： c？ [1]",
		"  ..hidden  ":     "hidden [1]",
		"":                 "X [1]",
	}
	for title, want := range cases {
		if got := FileName(&media.Media{Site: "X", ID: "1", Title: title}); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}
