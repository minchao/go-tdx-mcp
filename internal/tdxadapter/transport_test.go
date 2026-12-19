package tdxadapter

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestObserverLogs(t *testing.T) {
	f := newFakeTDX(t)
	var buf syncBuffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := newTestClient(t, f, func(o *Options) { o.Logger = logger })
	fixture, err := os.ReadFile("testdata/api/basic/v2/Bus/Route/City/Taipei.json")
	if err != nil {
		t.Fatal(err)
	}
	f.override("/api/basic/v2/Bus/Route/City/Taipei", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Ratelimit-Limit-Minute", "5")
		w.Header().Set("X-Ratelimit-Remaining-Minute", "4")
		_, _ = w.Write(fixture)
	})
	for range 2 {
		if _, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市", Query: "307"}); err != nil {
			t.Fatal(err)
		}
	}
	logs := buf.String()
	for _, want := range []string{"kind=token", "kind=api", "path=/api/basic/v2/Bus/Route/City/Taipei", "status=200", "ratelimit_remaining=4/m", "cache hit"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}
	for _, secret := range []string{"secret", "test-token", "Bearer"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q:\n%s", secret, logs)
		}
	}
}
