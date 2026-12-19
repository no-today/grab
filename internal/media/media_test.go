package media

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSecondsJSON(t *testing.T) {
	in := Seconds(1360 * time.Millisecond)
	raw, _ := json.Marshal(in)
	if string(raw) != "1.36" {
		t.Errorf("marshal: %s", raw)
	}
	var out Seconds
	if err := json.Unmarshal([]byte("213"), &out); err != nil || out.D() != 213*time.Second {
		t.Errorf("unmarshal: %v %v", out.D(), err)
	}
}
