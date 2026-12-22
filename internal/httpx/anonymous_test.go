package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnonymousRequestLeavesCookiesAlone(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "guest", Value: "1"})
	}))
	defer srv.Close()
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c.SetCookie(srv.URL, "auth", "secret")
	if _, err := c.Text(t.Context(), Req{URL: srv.URL, Anonymous: true}); err != nil || got != "" {
		t.Errorf("sent %q, err %v", got, err)
	}
	if c.Cookie(srv.URL, "guest") != "" {
		t.Error("anonymous answer changed the cookie jar")
	}
	if _, err := c.Text(t.Context(), Req{URL: srv.URL}); err != nil || got != "auth=secret" {
		t.Errorf("sent %q, err %v", got, err)
	}
}
