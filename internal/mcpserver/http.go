package mcpserver

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTPOptions configures the stateless Streamable HTTP handler.
type HTTPOptions struct {
	Version   string
	AuthToken string
	Logger    *slog.Logger

	// DisableLocalhostProtection turns off the SDK's DNS rebinding check, which rejects requests
	// that arrive on a loopback address with a non-localhost Host header. Enable it only when a
	// same-pod sidecar (auth proxy, service mesh) forwards traffic to 127.0.0.1.
	DisableLocalhostProtection bool

	// Draining, when non-nil and returning true, makes /readyz report 503 so Kubernetes stops
	// routing new traffic while in-flight and late-arriving requests are still served.
	Draining func() bool
}

// NewHTTPHandler creates an http.Handler serving /mcp (stateless Streamable HTTP), /healthz
// (liveness) and /readyz (readiness). It uses the official SDK's built-in localhost DNS rebinding
// protection, request body bounds, request cancellation propagation, Go's standard
// http.CrossOriginProtection, and optional Bearer auth.
func NewHTTPHandler(server *mcp.Server, opts HTTPOptions) http.Handler {
	streamOpts := &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		Logger:                       opts.Logger,
		PropagateRequestCancellation: true,
		DisableLocalhostProtection:   opts.DisableLocalhostProtection,
	}

	var mcpHandler http.Handler = mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, streamOpts)

	// Wrap with Go standard library cross-origin protection (preferred over deprecated SDK field).
	cop := http.NewCrossOriginProtection()
	mcpHandler = cop.Handler(mcpHandler)

	if opts.AuthToken != "" {
		mcpHandler = bearerAuthMiddleware(opts.AuthToken, mcpHandler)
	}

	version := opts.Version
	if version == "" {
		version = "dev"
	}

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	// Liveness: the process is up and serving HTTP. Stays 200 while draining so the kubelet does
	// not restart a pod that is shutting down on purpose.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, "ok", version)
	})
	// Readiness: 503 once shutdown has begun, so the pod is removed from Service endpoints.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if opts.Draining != nil && opts.Draining() {
			writeStatus(w, http.StatusServiceUnavailable, "draining", version)
			return
		}
		writeStatus(w, http.StatusOK, "ok", version)
	})

	return mux
}

func writeStatus(w http.ResponseWriter, code int, status, version string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  status,
		"version": version,
	})
}

func bearerAuthMiddleware(expectedToken string, next http.Handler) http.Handler {
	expected := []byte(expectedToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(authHeader, "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(token), expected) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="go-tdx-mcp"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
