package tdxadapter

import (
	"log/slog"
	"net/http"
	"time"
)

// observer is the base transport of the go-tdx client: it sees every request
// actually sent, token requests and 429 retries included. It logs them at
// debug level, with the remaining quota (§4.1). It never logs
// headers or bodies: they carry the bearer token and the client secret.
type observer struct {
	next     http.RoundTripper
	logger   *slog.Logger
	tokenURL string
}

func (o *observer) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := o.next.RoundTrip(req)
	if o.logger.Enabled(req.Context(), slog.LevelDebug) {
		attrs := []any{"method", req.Method, "duration_ms", time.Since(start).Milliseconds()}
		if req.URL.String() == o.tokenURL {
			attrs = append(attrs, "kind", "token")
		} else {
			attrs = append(attrs, "kind", "api", "path", req.URL.Path, "query", req.URL.RawQuery)
		}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
		} else {
			attrs = append(attrs, "status", resp.StatusCode)
			if v := remainingHeader(resp.Header); v != "" {
				attrs = append(attrs, "ratelimit_remaining", v)
			}
		}
		o.logger.DebugContext(req.Context(), "tdx request", attrs...)
	}
	return resp, err
}

func remainingHeader(h http.Header) string {
	if v := h.Get("X-Ratelimit-Remaining-Second"); v != "" {
		return v + "/s"
	}
	if v := h.Get("X-Ratelimit-Remaining-Minute"); v != "" {
		return v + "/m"
	}
	return ""
}
