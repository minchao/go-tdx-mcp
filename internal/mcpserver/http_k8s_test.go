package mcpserver

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

// sidecarRequest simulates a same-pod proxy forwarding to 127.0.0.1 while preserving the
// Service Host header, which is what the SDK's DNS rebinding check looks at.
func sidecarRequest(t *testing.T) *http.Request {
	t.Helper()
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	req := httptest.NewRequest(http.MethodPost, "http://go-tdx-mcp.default.svc.cluster.local:8080/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	ctx := context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080})
	return req.WithContext(ctx)
}

func TestHTTPHandlerLocalhostProtectionToggle(t *testing.T) {
	adapter, _ := tdxadapter.NewClient(tdxadapter.Options{})
	srv := New(adapter, Options{Version: "test"})

	rec := httptest.NewRecorder()
	NewHTTPHandler(srv, HTTPOptions{}).ServeHTTP(rec, sidecarRequest(t))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("default: sidecar loopback request status = %d, want 403 (DNS rebinding protection)", rec.Code)
	}

	rec = httptest.NewRecorder()
	NewHTTPHandler(srv, HTTPOptions{DisableLocalhostProtection: true}).ServeHTTP(rec, sidecarRequest(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("disabled: sidecar loopback request status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
}

func TestHTTPHandlerReadinessDraining(t *testing.T) {
	adapter, _ := tdxadapter.NewClient(tdxadapter.Options{})
	var draining atomic.Bool
	handler := NewHTTPHandler(New(adapter, Options{Version: "test"}), HTTPOptions{AuthToken: "tok", Draining: draining.Load})

	get := func(path string) int {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
		return rec.Code
	}

	if got := get("/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz before drain = %d, want 200", got)
	}
	draining.Store(true)
	if got := get("/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("/readyz while draining = %d, want 503", got)
	}
	if got := get("/healthz"); got != http.StatusOK {
		t.Fatalf("/healthz while draining = %d, want 200 (liveness must not fail during shutdown)", got)
	}
}

func TestHTTPHandlerBearerAuth(t *testing.T) {
	adapter, _ := tdxadapter.NewClient(tdxadapter.Options{})
	handler := NewHTTPHandler(New(adapter, Options{Version: "test"}), HTTPOptions{AuthToken: "tok"})

	call := func(auth string) *httptest.ResponseRecorder {
		body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for _, auth := range []string{"", "Bearer wrong", "tok", "Basic tok"} {
		if rec := call(auth); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("auth %q: status = %d, want 401 with WWW-Authenticate", auth, rec.Code)
		}
	}
	if rec := call("Bearer tok"); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("tdx_get_bus_arrivals")) {
		t.Errorf("valid token: status = %d, body = %.200s", rec.Code, rec.Body.String())
	}
	// Probes need no token.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/healthz = %d", rec.Code)
	}
}
