// Package config loads the go-tdx-mcp configuration from environment
// variables and command-line flags.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"

	DefaultAddr            = "127.0.0.1:8080"
	DefaultShutdownTimeout = 10 * time.Second

	DefaultTimeout        = 30 * time.Second
	DefaultCacheMaxBytes  = 64 * 1024 * 1024 // 64 MiB
	DefaultMaxConcurrency = 4
	DefaultCallBudget     = 2
	DefaultRateLimit      = "5/m"
	DefaultLogLevel       = "info"

	LogFormatText = "text"
	LogFormatJSON = "json"
)

// AllToolsets lists every implemented toolset name in canonical order.
var AllToolsets = []string{
	"bus",
	"rail",
	"bike",
	"alert",
	"common",
	"nearby",
	"tourism",
	"air",
	"raw",
	"rail_ext",
	"air_ext",
	"tourism_ext",
	"ship",
	"bus_ext",
}

// DefaultToolsets lists the toolsets enabled when --toolsets=default.
var DefaultToolsets = []string{
	"bus",
	"rail",
	"bike",
	"alert",
}

// RateLimit is the client-side limit passed to tdx.WithRateLimit: at most
// N API requests in any Period. N == 0 disables it.
type RateLimit struct {
	N      int
	Period time.Duration
}

func (r RateLimit) String() string {
	if r.N == 0 {
		return "0"
	}
	unit := "s"
	if r.Period == time.Minute {
		unit = "m"
	}
	return fmt.Sprintf("%d/%s", r.N, unit)
}

// Config holds runtime configuration for the go-tdx-mcp server.
type Config struct {
	ClientID             string
	ClientSecret         string
	StrictAuth           bool
	Transport            string
	Addr                 string
	AuthToken            string
	AllowUnauthenticated bool
	Toolsets             map[string]bool
	RateLimit            RateLimit
	Timeout              time.Duration
	CallBudget           int
	MaxConcurrency       int
	CacheEnabled         bool
	CacheMaxBytes        int64
	LogLevel             slog.Level
	LogFormat            string

	// DisableLocalhostProtection turns off the SDK's DNS rebinding check, which rejects requests
	// that arrive on a loopback address with a non-localhost Host header. Only needed when a
	// same-pod sidecar (auth proxy, service mesh) forwards traffic to 127.0.0.1.
	DisableLocalhostProtection bool
	// ShutdownDelay keeps serving after SIGTERM while /readyz reports 503, so Kubernetes can
	// remove the pod from Service endpoints before the listener closes.
	ShutdownDelay time.Duration
	// ShutdownTimeout bounds how long in-flight requests may take to finish after the delay.
	ShutdownTimeout time.Duration
}

// HasCredentials reports whether both TDX credentials are set.
func (c *Config) HasCredentials() bool {
	return c.ClientID != "" && c.ClientSecret != ""
}

// Load parses configuration from environment variables and CLI flags.
// CLI flags override environment variables; secrets (the TDX credentials
// and TDX_MCP_AUTH_TOKEN) are read only from environment variables so they
// never appear in ps output.
func Load(args []string, getenv func(string) string) (*Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	strictAuth, err := envBool(getenv, "TDX_MCP_STRICT_AUTH", false)
	if err != nil {
		return nil, err
	}
	timeout, err := envDuration(getenv, "TDX_MCP_TIMEOUT", DefaultTimeout)
	if err != nil {
		return nil, err
	}
	callBudget, err := envInt(getenv, "TDX_MCP_CALL_BUDGET", DefaultCallBudget)
	if err != nil {
		return nil, err
	}
	maxConcurrency, err := envInt(getenv, "TDX_MCP_MAX_CONCURRENCY", DefaultMaxConcurrency)
	if err != nil {
		return nil, err
	}
	cacheEnabled, err := envBool(getenv, "TDX_MCP_CACHE", true)
	if err != nil {
		return nil, err
	}
	allowUnauth, err := envBool(getenv, "TDX_MCP_ALLOW_UNAUTHENTICATED", false)
	if err != nil {
		return nil, err
	}
	disableLocalhostProtection, err := envBool(getenv, "TDX_MCP_DISABLE_LOCALHOST_PROTECTION", false)
	if err != nil {
		return nil, err
	}
	shutdownDelay, err := envDuration(getenv, "TDX_MCP_SHUTDOWN_DELAY", 0)
	if err != nil {
		return nil, err
	}
	shutdownTimeout, err := envDuration(getenv, "TDX_MCP_SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		ClientID:                   strings.TrimSpace(getenv("TDX_CLIENT_ID")),
		ClientSecret:               strings.TrimSpace(getenv("TDX_CLIENT_SECRET")),
		StrictAuth:                 strictAuth,
		Transport:                  envString(getenv, "TDX_MCP_TRANSPORT", TransportStdio),
		Addr:                       envString(getenv, "TDX_MCP_ADDR", DefaultAddr),
		AuthToken:                  strings.TrimSpace(getenv("TDX_MCP_AUTH_TOKEN")),
		AllowUnauthenticated:       allowUnauth,
		DisableLocalhostProtection: disableLocalhostProtection,
		ShutdownDelay:              shutdownDelay,
		ShutdownTimeout:            shutdownTimeout,
		Timeout:                    timeout,
		CallBudget:                 callBudget,
		MaxConcurrency:             maxConcurrency,
		CacheEnabled:               cacheEnabled,
		LogFormat:                  envString(getenv, "TDX_MCP_LOG_FORMAT", LogFormatText),
	}

	toolsetsSpec := envString(getenv, "TDX_MCP_TOOLSETS", "default")
	rateLimitSpec := envString(getenv, "TDX_MCP_RATE_LIMIT", DefaultRateLimit)
	logLevelStr := envString(getenv, "TDX_MCP_LOG_LEVEL", DefaultLogLevel)
	cacheMaxBytesSpec := envString(getenv, "TDX_MCP_CACHE_MAX_BYTES", "")

	fs := flag.NewFlagSet("tdx-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&cfg.StrictAuth, "strict-auth", cfg.StrictAuth, "Exit immediately if TDX_CLIENT_ID or TDX_CLIENT_SECRET is not set")
	fs.StringVar(&cfg.Transport, "transport", cfg.Transport, "MCP transport: stdio or http")
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address when transport=http")
	fs.BoolVar(&cfg.AllowUnauthenticated, "allow-unauthenticated", cfg.AllowUnauthenticated, "Allow HTTP mode to listen on a non-loopback address without TDX_MCP_AUTH_TOKEN")
	fs.BoolVar(&cfg.DisableLocalhostProtection, "disable-localhost-protection", cfg.DisableLocalhostProtection, "Disable DNS rebinding protection for requests arriving on loopback (only for same-pod sidecar proxies)")
	fs.DurationVar(&cfg.ShutdownDelay, "shutdown-delay", cfg.ShutdownDelay, "HTTP mode: keep serving this long after SIGTERM while /readyz returns 503")
	fs.DurationVar(&cfg.ShutdownTimeout, "shutdown-timeout", cfg.ShutdownTimeout, "HTTP mode: maximum time to wait for in-flight requests during shutdown")
	fs.StringVar(&toolsetsSpec, "toolsets", toolsetsSpec, "Enabled toolsets: default, all, or comma-separated names")
	fs.StringVar(&rateLimitSpec, "rate-limit", rateLimitSpec, "TDX API requests allowed per window, N/s or N/m (0 disables)")
	fs.DurationVar(&cfg.Timeout, "timeout", cfg.Timeout, "Timeout of one upstream request, including rate-limit waits and 429 retries")
	fs.IntVar(&cfg.CallBudget, "call-budget", cfg.CallBudget, "Maximum TDX API requests one tool call may send (cache hits and token requests excluded)")
	fs.IntVar(&cfg.MaxConcurrency, "max-concurrency", cfg.MaxConcurrency, "Maximum concurrent requests to TDX")
	fs.BoolVar(&cfg.CacheEnabled, "cache", cfg.CacheEnabled, "Enable the bounded in-memory TTL cache")
	fs.StringVar(&cacheMaxBytesSpec, "cache-max-bytes", cacheMaxBytesSpec, "Memory budget of the cache (e.g. 64MiB)")
	fs.StringVar(&logLevelStr, "log-level", logLevelStr, "Log level: debug, info, warn, error")
	fs.StringVar(&cfg.LogFormat, "log-format", cfg.LogFormat, "Log format: text or json")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, &HelpError{Usage: usage(fs)}
		}
		return nil, fmt.Errorf("%w (run with --help to list the flags)", err)
	}

	cfg.Transport = strings.ToLower(strings.TrimSpace(cfg.Transport))
	if cfg.Transport != TransportStdio && cfg.Transport != TransportHTTP {
		return nil, fmt.Errorf("invalid transport %q: must be %q or %q", cfg.Transport, TransportStdio, TransportHTTP)
	}
	if cfg.RateLimit, err = ParseRateLimit(rateLimitSpec); err != nil {
		return nil, err
	}
	if cfg.Timeout <= 0 {
		return nil, errors.New("timeout must be positive")
	}
	if cfg.CallBudget < 1 {
		return nil, errors.New("call-budget must be at least 1")
	}
	if cfg.MaxConcurrency <= 0 {
		return nil, errors.New("max-concurrency must be positive")
	}
	if cfg.ShutdownDelay < 0 {
		return nil, errors.New("shutdown-delay must not be negative")
	}
	if cfg.ShutdownTimeout <= 0 {
		return nil, errors.New("shutdown-timeout must be positive")
	}
	cfg.CacheMaxBytes = DefaultCacheMaxBytes
	if strings.TrimSpace(cacheMaxBytesSpec) != "" {
		if cfg.CacheMaxBytes, err = ParseByteSize(cacheMaxBytesSpec); err != nil {
			return nil, fmt.Errorf("invalid cache-max-bytes %q: %w", cacheMaxBytesSpec, err)
		}
	}
	cfg.LogFormat = strings.ToLower(strings.TrimSpace(cfg.LogFormat))
	if cfg.LogFormat != LogFormatText && cfg.LogFormat != LogFormatJSON {
		return nil, fmt.Errorf("invalid log-format %q: must be %q or %q", cfg.LogFormat, LogFormatText, LogFormatJSON)
	}
	if cfg.Toolsets, err = ParseToolsets(toolsetsSpec); err != nil {
		return nil, err
	}
	if cfg.LogLevel, err = parseLogLevel(logLevelStr); err != nil {
		return nil, err
	}
	if cfg.StrictAuth && !cfg.HasCredentials() {
		return nil, errors.New("TDX_CLIENT_ID and TDX_CLIENT_SECRET are required when strict-auth is enabled (apply for a key at https://tdx.transportdata.tw/)")
	}
	if cfg.Transport == TransportHTTP {
		isLoopback, err := isLoopbackAddr(cfg.Addr)
		if err != nil {
			return nil, fmt.Errorf("invalid addr %q: %w", cfg.Addr, err)
		}
		if !isLoopback && cfg.AuthToken == "" && !cfg.AllowUnauthenticated {
			return nil, fmt.Errorf("refusing to listen on non-loopback address %q without TDX_MCP_AUTH_TOKEN; set TDX_MCP_AUTH_TOKEN or explicitly pass --allow-unauthenticated", cfg.Addr)
		}
	}
	return cfg, nil
}

func isLoopbackAddr(addr string) (bool, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false, err
	}
	if port == "" {
		return false, errors.New("missing port")
	}
	if host == "" {
		// ":8080" binds all interfaces, not loopback.
		return false, nil
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	// Hostnames other than "localhost" may resolve to any interface, so treat them as non-loopback.
	ip, parseErr := netip.ParseAddr(host)
	return parseErr == nil && ip.IsLoopback(), nil
}

// HelpError is returned by Load for -h or --help. It wraps flag.ErrHelp and
// carries the usage text, which the caller prints before exiting with 0.
type HelpError struct{ Usage string }

func (e *HelpError) Error() string { return e.Usage }
func (e *HelpError) Unwrap() error { return flag.ErrHelp }

func usage(fs *flag.FlagSet) string {
	var b strings.Builder
	b.WriteString("Usage: tdx-mcp [flags]\n\n")
	b.WriteString("MCP server for Taiwan public transport data from TDX (https://tdx.transportdata.tw/).\n")
	b.WriteString("Every flag can also be set with its TDX_MCP_* environment variable (e.g. --rate-limit and\n")
	b.WriteString("TDX_MCP_RATE_LIMIT); flags take precedence. TDX_CLIENT_ID, TDX_CLIENT_SECRET and\n")
	b.WriteString("TDX_MCP_AUTH_TOKEN are read only from the environment.\n\nFlags:\n")
	fs.SetOutput(&b)
	fs.PrintDefaults()
	fs.SetOutput(io.Discard)
	return b.String()
}

// BudgetWarning returns a warning when one tool call may use more than half
// of the requests the rate limit allows per minute, or "" when it does not.
func (c *Config) BudgetWarning() string {
	if c.RateLimit.N == 0 {
		return ""
	}
	perMinute := float64(c.RateLimit.N) * float64(time.Minute) / float64(c.RateLimit.Period)
	if float64(c.CallBudget) > perMinute/2 {
		return fmt.Sprintf("call budget %d exceeds half of the rate limit %s: one tool call can use most of a minute's quota", c.CallBudget, c.RateLimit)
	}
	return ""
}

// clientTimeout is the shortest tool-call timeout among common MCP clients
// (Claude Desktop and some Cursor paths give up after about 60 seconds).
const clientTimeout = 60 * time.Second

// TimeoutWarning returns a warning when one tool call, bounded at 1.5 times
// the upstream timeout, can outlast common MCP clients, or "" when it cannot.
func (c *Config) TimeoutWarning() string {
	if call := c.Timeout * 3 / 2; call > clientTimeout {
		return fmt.Sprintf("timeout %s lets one tool call run %s, longer than the ~%s some MCP clients wait: they may give up before the rate-limit message arrives", c.Timeout, call, clientTimeout)
	}
	return ""
}

// ParseRateLimit parses "N/s" or "N/m"; "0" disables the limit.
func ParseRateLimit(raw string) (RateLimit, error) {
	s := strings.TrimSpace(raw)
	if s == "0" {
		return RateLimit{}, nil
	}
	num, unit, ok := strings.Cut(s, "/")
	n, err := strconv.Atoi(strings.TrimSpace(num))
	if !ok || err != nil || n <= 0 {
		return RateLimit{}, fmt.Errorf("invalid rate-limit %q: want N/s or N/m with N > 0, or 0 to disable", raw)
	}
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "s":
		return RateLimit{N: n, Period: time.Second}, nil
	case "m":
		return RateLimit{N: n, Period: time.Minute}, nil
	default:
		return RateLimit{}, fmt.Errorf("invalid rate-limit %q: unit must be s or m", raw)
	}
}

// ParseByteSize parses a byte size string such as "67108864", "64MiB", "64MB", "512KiB", or "1GiB".
func ParseByteSize(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, errors.New("expected positive number with optional unit (e.g. 64MiB)")
	}
	num, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil || num <= 0 {
		return 0, errors.New("size must be a positive integer")
	}
	var mult int64
	switch strings.ToLower(strings.TrimSpace(s[i:])) {
	case "", "b":
		mult = 1
	case "k", "kb":
		mult = 1000
	case "kib":
		mult = 1024
	case "m", "mb":
		mult = 1000 * 1000
	case "mib":
		mult = 1024 * 1024
	case "g", "gb":
		mult = 1000 * 1000 * 1000
	case "gib":
		mult = 1024 * 1024 * 1024
	default:
		return 0, fmt.Errorf("unknown byte unit %q (supported: B, KB, KiB, MB, MiB, GB, GiB)", s[i:])
	}
	if num > (1<<63-1)/mult {
		return 0, errors.New("byte size overflows int64")
	}
	return num * mult, nil
}

// ParseToolsets resolves a toolsets specification ("default", "all", or comma-separated names).
func ParseToolsets(spec string) (map[string]bool, error) {
	valid := make(map[string]bool, len(AllToolsets))
	for _, ts := range AllToolsets {
		valid[ts] = true
	}
	spec = strings.TrimSpace(spec)
	if spec == "" {
		spec = "default"
	}
	res := make(map[string]bool)
	for part := range strings.SplitSeq(spec, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		switch {
		case name == "":
		case name == "all":
			for _, ts := range AllToolsets {
				res[ts] = true
			}
		case name == "default":
			for _, ts := range DefaultToolsets {
				res[ts] = true
			}
		case valid[name]:
			res[name] = true
		default:
			return nil, fmt.Errorf("unknown toolset %q (valid: %s)", name, strings.Join(AllToolsets, ", "))
		}
	}
	if len(res) == 0 {
		return nil, errors.New("at least one toolset must be enabled")
	}
	return res, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid log-level %q: must be debug, info, warn, or error", raw)
	}
}

func envString(getenv func(string) string, key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(getenv func(string) string, key string, def bool) (bool, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid boolean value for %s %q: %w", key, v, err)
	}
	return b, nil
}

func envInt(getenv func(string) string, key string, def int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("invalid integer value for %s %q: %w", key, v, err)
	}
	return n, nil
}

func envDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid duration value for %s %q: %w", key, v, err)
	}
	return d, nil
}
