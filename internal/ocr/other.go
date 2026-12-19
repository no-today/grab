//go:build !darwin

package ocr

import "github.com/no-today/grab/internal/media"

// Recognize 在非 macOS 上不可用。
func Recognize(path string, langs []string) ([]Line, error) {
	return nil, media.Errorf(media.ErrNeedsRuntime, "", "reading text on screen needs macOS (Vision)")
}
