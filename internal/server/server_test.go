package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/punnie/xlongener/internal/longener"
)

type mapStore map[string]string

func (m mapStore) Get(k string) (string, bool) { v, ok := m[k]; return v, ok }
func (m mapStore) Put(k, v string) error       { m[k] = v; return nil }

func newTestServer() http.Handler {
	public := fstest.MapFS{
		"index.html": {Data: []byte("<h1>xLongener</h1>")},
		"site.css":   {Data: []byte("body{}")},
	}
	return New(longener.New(mapStore{}), public, nil)
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRoundTrip(t *testing.T) {
	h := newTestServer()

	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/create?url="+url.QueryEscape("example.com/a"), nil),
		func() *http.Request {
			r := httptest.NewRequest("POST", "/create", strings.NewReader("url=example.com%2Fa"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return r
		}(),
	} {
		rec := do(h, req)
		if rec.Code != 200 {
			t.Fatalf("%s /create: %d %s", req.Method, rec.Code, rec.Body)
		}
		key := rec.Body.String()
		if !longener.IsKey(key) {
			t.Fatalf("bad key %q", key)
		}

		rec = do(h, httptest.NewRequest("GET", "/"+key, nil))
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "http://example.com/a" {
			t.Fatalf("redirect: %d %q", rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestErrors(t *testing.T) {
	h := newTestServer()
	cases := []struct {
		method, target string
		want           int
	}{
		{"GET", "/create?url=javascript:alert(1)", 400},
		{"GET", "/create", 400},
		{"GET", "/" + longener.Transform("unknown"), 404},
		{"GET", "/nope", 404},
		{"DELETE", "/create", 405},
	}
	for _, c := range cases {
		if rec := do(h, httptest.NewRequest(c.method, c.target, nil)); rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.target, rec.Code, c.want)
		}
	}
}

func TestStatic(t *testing.T) {
	h := newTestServer()
	for path, want := range map[string]string{"/": "xLongener", "/site.css": "body{}"} {
		rec := do(h, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s = %d %q", path, rec.Code, rec.Body)
		}
	}
	if rec := do(h, httptest.NewRequest("GET", "/healthz", nil)); rec.Code != 200 {
		t.Errorf("healthz = %d", rec.Code)
	}
}
