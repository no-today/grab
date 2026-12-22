package extractor

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/no-today/grab/internal/httpx"
	"github.com/no-today/grab/internal/media"
)

type fakeSite struct {
	name string
	host string // 空表示匹配全部
	err  error
}

func (s fakeSite) Name() string          { return s.name }
func (s fakeSite) Match(u *url.URL) bool { return s.host == "" || u.Host == s.host }
func (s fakeSite) Extract(context.Context, *Env, *url.URL) (*media.Media, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &media.Media{ID: "own"}, nil
}

type fakeBackup struct {
	err   error
	calls int
}

func (b *fakeBackup) Name() string { return "backup" }
func (b *fakeBackup) Extract(context.Context, string, int) (*media.Media, error) {
	b.calls++
	if b.err != nil {
		return nil, b.err
	}
	return &media.Media{Site: "Theirs", ID: "b"}, nil
}

// 后备只在换工具可能有用时启用；站点已给出明确答复的失败直接返回。
func TestBackupOnlyWhenItHelps(t *testing.T) {
	code := func(c media.Code) error { return media.Errorf(c, "", "x") }
	gone := media.Wrap(media.ErrNotFound, "", &httpx.StatusError{Status: 404}, "refused")
	for _, c := range []struct {
		name, url string
		err       error
		used      bool
	}{
		{"success", "https://a.com", nil, false},
		{"changed", "https://a.com", code(media.ErrChanged), true},
		{"runtime", "https://a.com", code(media.ErrNeedsRuntime), true},
		{"unclassified", "https://a.com", &httpx.StatusError{Status: 403}, true},
		{"deleted", "https://a.com", code(media.ErrNotFound), false},
		{"login", "https://a.com", code(media.ErrLoginRequired), false},
		{"limited", "https://a.com", code(media.ErrRateLimited), false},
		{"region", "https://a.com", code(media.ErrGeoBlocked), false},
		{"offline", "https://a.com", code(media.ErrNetwork), false},
		{"page without video", "https://other.com", code(media.ErrNotFound), true},
		{"page missing", "https://other.com", gone, false},
	} {
		b := &fakeBackup{}
		r := NewRegistry([]Extractor{fakeSite{"A", "a.com", c.err}}, fakeSite{"Generic", "", c.err})
		m, err := r.Extract(t.Context(), Env{Backup: b}, c.url)
		if (b.calls == 1) != c.used {
			t.Errorf("%s: backup calls = %d", c.name, b.calls)
		}
		if c.used && (err != nil || m.Via != "backup" || m.PageURL == "") {
			t.Errorf("%s: got %+v err %v", c.name, m, err)
		}
		if c.used && (m.Site == "A") != (c.url == "https://a.com") {
			t.Errorf("%s: site = %s", c.name, m.Site)
		}
	}
}

func TestBackupFailureKeepsCode(t *testing.T) {
	r := NewRegistry([]Extractor{fakeSite{"A", "a.com", media.Errorf(media.ErrChanged, "A", "broken")}}, nil)
	_, err := r.Extract(t.Context(), Env{Backup: &fakeBackup{err: errors.New("theirs")}}, "https://a.com")
	if media.CodeOf(err) != media.ErrChanged || !strings.Contains(err.Error(), "theirs") {
		t.Errorf("err = %v", err)
	}
	_, err = r.Extract(t.Context(), Env{Backup: &fakeBackup{err: media.Errorf(media.ErrUnsupported, "", "nope")}}, "https://a.com")
	if strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v", err)
	}
	if _, err := r.Extract(t.Context(), Env{}, "https://a.com"); media.CodeOf(err) != media.ErrChanged {
		t.Errorf("without backup: %v", err)
	}
}
