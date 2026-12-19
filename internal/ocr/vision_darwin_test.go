package ocr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecognize(t *testing.T) {
	img, err := drawText(t.TempDir(), "Hello 世界 2026")
	if err != nil {
		t.Skip("cannot render a test image:", err)
	}
	lines, err := Recognize(img, Langs)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, l := range lines {
		all = append(all, l.Text)
		if l.Confidence <= 0 || l.W <= 0 || l.H <= 0 {
			t.Errorf("line %+v: want confidence and box", l)
		}
	}
	got := strings.Join(all, " ")
	for _, want := range []string{"Hello", "世界", "2026"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
}

// drawText 借系统自带的 Quick Look（qlmanage）把一段 HTML 渲染成 PNG：ffmpeg 无 drawtext，Go 标准库无字体。
func drawText(dir, text string) (string, error) {
	page := filepath.Join(dir, "text.html")
	html := fmt.Sprintf(`<html><head><meta charset="utf-8"></head><body style="background:#fff;margin:40px"><p style="font-size:72px;color:#000">%s</p></body></html>`, text)
	if err := os.WriteFile(page, []byte(html), 0o644); err != nil {
		return "", err
	}
	if out, err := exec.Command("qlmanage", "-t", "-s", "800", "-o", dir, page).CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, out)
	}
	img := page + ".png"
	_, err := os.Stat(img)
	return img, err
}
