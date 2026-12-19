package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minchao/go-tdx-mcp/internal/mcpserver"
	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func TestServeHTTPDrainsBeforeShutdown(t *testing.T) {
	adapter, err := tdxadapter.NewClient(tdxadapter.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var draining atomic.Bool
	handler := mcpserver.NewHTTPHandler(mcpserver.New(adapter, mcpserver.Options{}), mcpserver.HTTPOptions{Draining: draining.Load})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	ctx, cancel := context.WithCancel(context.Background())
	const delay = 400 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- serveHTTP(ctx, ln, handler, &draining, delay, 2*time.Second, logger) }()

	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	status := func(path string) (int, error) {
		resp, err := client.Get(base + path)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}

	if code, err := status("/readyz"); err != nil || code != http.StatusOK {
		t.Fatalf("/readyz before SIGTERM = %d, %v; want 200", code, err)
	}

	start := time.Now()
	cancel() // what SIGTERM does via signal.NotifyContext

	// During the delay the pod must report not-ready but keep serving.
	time.Sleep(delay / 4)
	if code, err := status("/readyz"); err != nil || code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz during drain = %d, %v; want 503", code, err)
	}
	if code, err := status("/healthz"); err != nil || code != http.StatusOK {
		t.Fatalf("/healthz during drain = %d, %v; want 200 (still serving)", code, err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveHTTP returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveHTTP did not return after shutdown")
	}
	if elapsed := time.Since(start); elapsed < delay {
		t.Fatalf("server shut down after %v, before the %v shutdown delay elapsed", elapsed, delay)
	}
	if _, err := status("/healthz"); err == nil {
		t.Fatal("server still accepting connections after shutdown")
	}
}

func TestServeHTTPNoDelayShutsDownPromptly(t *testing.T) {
	var draining atomic.Bool
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveHTTP(ctx, ln, http.NotFoundHandler(), &draining, 0, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveHTTP error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serveHTTP with zero delay did not shut down promptly")
	}
	if !draining.Load() {
		t.Error("draining flag not set on shutdown")
	}
}
