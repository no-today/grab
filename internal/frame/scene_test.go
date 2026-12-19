package frame

import (
	"bytes"
	"testing"
	"time"
)

// TestDetect：渐变过渡逐帧差值小，但与锚点累计超过阈值即记为切换，并后移到画面稳定处；MinGap 内的闪变并入上一次切换。
func TestDetect(t *testing.T) {
	const n = sceneW * sceneH
	var stream bytes.Buffer
	level := func(v byte, secs int) {
		for range secs {
			stream.Write(bytes.Repeat([]byte{v}, n))
		}
	}
	level(0, 20)
	for v := byte(3); v <= 30; v += 3 { // 10 秒渐变，每帧只差 3
		level(v, 1)
	}
	level(30, 20)
	level(200, 2) // 距上一次切换不足 MinGap
	level(30, 20)
	got, err := detect(&stream, time.Minute, SceneOptions{Threshold: 8, MinGap: 10 * time.Second}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].At != time.Minute || got[1].At != time.Minute+28*time.Second || got[2].At != time.Minute+52*time.Second {
		t.Fatalf("got %+v", got)
	}
}

func TestDense(t *testing.T) {
	at := func(secs ...int) []Change {
		var out []Change
		for _, s := range secs {
			out = append(out, Change{At: time.Duration(s) * time.Second})
		}
		return out
	}
	if Dense(at(0, 20, 40, 60), 80*time.Second) {
		t.Error("slides every 20 s are not dense")
	}
	if !Dense(at(0, 10, 20, 30, 40, 50), time.Minute) {
		t.Error("a change every 10 s is dense")
	}
}
