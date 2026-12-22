package cli

import (
	"context"
	"io"
	"net/url"
	"slices"
	"testing"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

type ownSite struct{}

func (ownSite) Name() string        { return "Own" }
func (ownSite) Match(*url.URL) bool { return true }
func (ownSite) Extract(context.Context, *extractor.Env, *url.URL) (*media.Media, error) {
	return &media.Media{ID: "x"}, nil
}

type stubBackup struct{}

func (stubBackup) Name() string { return "backup" }
func (stubBackup) Extract(context.Context, string, int) (*media.Media, error) {
	return &media.Media{ID: "x"}, nil
}

// 地址一再被 403 拒绝时，最后一次重新解析换用后备工具；没有后备时仍由原解析器再试。
func TestRefusedLinkEndsWithBackup(t *testing.T) {
	reg := extractor.NewRegistry([]extractor.Extractor{ownSite{}}, nil)
	for _, c := range []struct {
		env  extractor.Env
		want []string
	}{
		{extractor.Env{Backup: stubBackup{}}, []string{"", "", "backup"}},
		{extractor.Env{}, []string{"", "", ""}},
	} {
		var via []string
		r := &runner{reg: reg, env: c.env, json: true, stdout: io.Discard, stderr: io.Discard, bar: newProgress(io.Discard)}
		r.run(t.Context(), []string{"https://a.com/x"}, func(_ context.Context, m *media.Media) (any, error) {
			via = append(via, m.Via)
			return nil, &httpx.StatusError{Status: 403}
		})
		if !slices.Equal(via, c.want) {
			t.Errorf("via = %q, want %q", via, c.want)
		}
	}
}
