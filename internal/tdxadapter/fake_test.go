package tdxadapter

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minchao/go-tdx"
)

// fakeTDX serves the token endpoint and the API paths from testdata/api,
// so tests go through the real go-tdx transport (OAuth2, retries, limits).
type fakeTDX struct {
	srv  *httptest.Server
	root string // fixture directory

	mu        sync.Mutex
	requests  []string // API requests: path?query
	tokens    int
	overrides map[string]http.HandlerFunc
	token     http.HandlerFunc
}

func newFakeTDX(t *testing.T) *fakeTDX {
	t.Helper()
	return newFakeTDXAt(t, filepath.Join("testdata", "api"))
}

func newFakeTDXAt(t *testing.T, root string) *fakeTDX {
	t.Helper()
	f := &fakeTDX{root: root, overrides: map[string]http.HandlerFunc{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTDX) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		f.mu.Lock()
		f.tokens++
		h := f.token
		f.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"test-token","token_type":"Bearer","expires_in":86400}`))
		return
	}
	if r.Header.Get("Authorization") != "Bearer test-token" {
		http.Error(w, `{"message":"Valid API Key Required"}`, http.StatusUnauthorized)
		return
	}
	// The real TDX answers an empty $format (a generated Params left
	// without Format) with HTTP 500.
	if q := r.URL.Query(); q.Has("$format") && q.Get("$format") == "" {
		http.Error(w, "<html>empty $format</html>", http.StatusInternalServerError)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
	h := f.overrides[r.URL.Path]
	f.mu.Unlock()
	if h != nil {
		h(w, r)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/api/")
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)+".json"))
	if err != nil {
		http.Error(w, `{"message":"no fixture for `+r.URL.Path+`"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (f *fakeTDX) override(path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.overrides[path] = h
}

func (f *fakeTDX) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// testNow is Monday 2026-12-21 08:00 in Taipei.
var testNow = time.Date(2026, 12, 21, 8, 0, 0, 0, tdx.Taipei)

func newTestClient(t *testing.T, f *fakeTDX, mod func(*Options)) *Client {
	t.Helper()
	opts := Options{
		ClientID:     "id",
		ClientSecret: "secret",
		Timeout:      5 * time.Second,
		CallBudget:   2,
		CacheEnabled: true,
		BasicURL:     f.srv.URL + "/api/basic",
		AdvancedURL:  f.srv.URL + "/api/advanced",
		TourismURL:   f.srv.URL + "/api/tourism",
		TokenURL:     f.srv.URL + "/token",
	}
	if mod != nil {
		mod(&opts)
	}
	c, err := NewClient(opts)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return testNow }
	return c
}
