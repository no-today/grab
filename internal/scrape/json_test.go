package scrape

import "testing"

func TestUnix(t *testing.T) {
	v := map[string]any{"t": 1702204169.0, "zero": 0.0}
	if got := Unix(v, "t"); got.Unix() != 1702204169 {
		t.Errorf("got %v", got)
	}
	for _, k := range []string{"zero", "missing"} {
		if got := Unix(v, k); !got.IsZero() {
			t.Errorf("%s: got %v, want zero time", k, got)
		}
	}
}
