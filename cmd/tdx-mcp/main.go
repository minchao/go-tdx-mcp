// Command tdx-mcp is an MCP server for Taiwan public transport data from TDX.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/config"
	"github.com/minchao/go-tdx-mcp/internal/mcpserver"
	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

var version = "dev"

func main() {
	err := run(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprint(os.Stdout, err.Error())
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "tdx-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load(args, os.Getenv)
	if err != nil {
		return err
	}

	// All logs go to stderr: stdout carries the JSON-RPC stream in stdio mode.
	logger := newLogger(cfg)
	if !cfg.HasCredentials() {
		logger.Warn("TDX_CLIENT_ID or TDX_CLIENT_SECRET is not set; MCP discovery works, but tool calls fail until both are configured")
	}
	for _, w := range []string{cfg.BudgetWarning(), cfg.TimeoutWarning()} {
		if w != "" {
			logger.Warn(w)
		}
	}

	adapter, err := tdxadapter.NewClient(tdxadapter.Options{
		ClientID:        cfg.ClientID,
		ClientSecret:    cfg.ClientSecret,
		RateLimitN:      cfg.RateLimit.N,
		RateLimitPeriod: cfg.RateLimit.Period,
		Timeout:         cfg.Timeout,
		CallBudget:      cfg.CallBudget,
		MaxConcurrency:  cfg.MaxConcurrency,
		CacheEnabled:    cfg.CacheEnabled,
		CacheMaxBytes:   cfg.CacheMaxBytes,
		UserAgent:       "go-tdx-mcp/" + version,
		Logger:          logger,
	})
	if err != nil {
		return err
	}

	server := mcpserver.New(adapter, mcpserver.Options{Version: version, Toolsets: cfg.Toolsets, Logger: logger})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cfg.Transport {
	case config.TransportStdio:
		logger.Info("starting go-tdx-mcp server", "transport", "stdio", "version", version,
			"rate_limit", cfg.RateLimit.String(), "call_budget", cfg.CallBudget)
		return server.Run(ctx, &mcp.StdioTransport{})

	case config.TransportHTTP:
		var draining atomic.Bool
		handler := mcpserver.NewHTTPHandler(server, mcpserver.HTTPOptions{
			Version:                    version,
			AuthToken:                  cfg.AuthToken,
			Logger:                     logger,
			DisableLocalhostProtection: cfg.DisableLocalhostProtection,
			Draining:                   draining.Load,
		})
		ln, err := net.Listen("tcp", cfg.Addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
		}
		logger.Info("starting go-tdx-mcp server",
			"transport", "http",
			"addr", ln.Addr().String(),
			"stateless", true,
			"auth_enabled", cfg.AuthToken != "",
			"localhost_protection", !cfg.DisableLocalhostProtection,
			"shutdown_delay", cfg.ShutdownDelay.String(),
			"rate_limit", cfg.RateLimit.String(),
			"call_budget", cfg.CallBudget,
			"version", version,
		)
		return serveHTTP(ctx, ln, handler, &draining, cfg.ShutdownDelay, cfg.ShutdownTimeout, logger)

	default:
		return fmt.Errorf("unsupported transport %q", cfg.Transport)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == config.LogFormatJSON {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// serveHTTP serves handler on ln until ctx is cancelled (SIGTERM/SIGINT), then drains:
//  1. mark draining so /readyz returns 503 while still serving requests for shutdownDelay,
//     giving Kubernetes time to remove the pod from Service endpoints;
//  2. stop accepting connections and wait up to shutdownTimeout for in-flight requests.
func serveHTTP(ctx context.Context, ln net.Listener, handler http.Handler, draining *atomic.Bool, shutdownDelay, shutdownTimeout time.Duration, logger *slog.Logger) error {
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	draining.Store(true)
	if shutdownDelay > 0 {
		logger.Info("draining: readiness now failing, still serving requests", "delay", shutdownDelay.String())
		timer := time.NewTimer(shutdownDelay)
		select {
		case <-timer.C:
		case err := <-errCh:
			timer.Stop()
			return err
		}
	}

	logger.Info("shutting down HTTP server", "timeout", shutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return <-errCh
}
