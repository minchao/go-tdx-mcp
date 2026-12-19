package config

import (
	"errors"
	"flag"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(nil, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimit != (RateLimit{N: 5, Period: time.Minute}) || cfg.CallBudget != 2 || cfg.Timeout != 30*time.Second || cfg.MaxConcurrency != 4 {
		t.Errorf("defaults = %+v", cfg)
	}
	if !cfg.Toolsets["bus"] || !cfg.Toolsets["rail"] || !cfg.Toolsets["bike"] || cfg.HasCredentials() {
		t.Errorf("toolsets = %v creds = %v", cfg.Toolsets, cfg.HasCredentials())
	}
	if w := cfg.BudgetWarning(); w != "" {
		t.Errorf("default budget warning = %q", w)
	}
}

func TestLoadFlagsOverrideEnv(t *testing.T) {
	cfg, err := Load([]string{"--rate-limit=10/s", "--call-budget=8", "--toolsets=rail"}, env(map[string]string{
		"TDX_CLIENT_ID": "id", "TDX_CLIENT_SECRET": "s", "TDX_MCP_RATE_LIMIT": "5/m", "TDX_MCP_CALL_BUDGET": "3",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimit != (RateLimit{N: 10, Period: time.Second}) || cfg.CallBudget != 8 || !cfg.HasCredentials() {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Toolsets["bus"] || !cfg.Toolsets["rail"] {
		t.Errorf("toolsets = %v", cfg.Toolsets)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		args []string
		env  map[string]string
		want string
	}{
		{[]string{"--rate-limit=5/h"}, nil, "unit must be s or m"},
		{[]string{"--rate-limit=x"}, nil, "invalid rate-limit"},
		{[]string{"--call-budget=0"}, nil, "call-budget"},
		{[]string{"--toolsets=weather"}, nil, "unknown toolset"},
		{[]string{"--transport=sse"}, nil, "invalid transport"},
		{[]string{"--transport=http", "--addr=nope"}, nil, "invalid addr"},
		{[]string{"--strict-auth"}, map[string]string{"TDX_CLIENT_ID": "id"}, "TDX_CLIENT_SECRET"},
	}
	for _, tc := range cases {
		if _, err := Load(tc.args, env(tc.env)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Load(%v) error = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestParseRateLimit(t *testing.T) {
	for in, want := range map[string]RateLimit{"0": {}, "5/m": {5, time.Minute}, "50/S": {50, time.Second}} {
		got, err := ParseRateLimit(in)
		if err != nil || got != want {
			t.Errorf("ParseRateLimit(%q) = %v, %v", in, got, err)
		}
	}
}

func TestBudgetWarning(t *testing.T) {
	cfg := &Config{RateLimit: RateLimit{5, time.Minute}, CallBudget: 5}
	if cfg.BudgetWarning() == "" {
		t.Error("5/m with budget 5 should warn")
	}
	cfg = &Config{RateLimit: RateLimit{5, time.Second}, CallBudget: 5}
	if w := cfg.BudgetWarning(); w != "" {
		t.Errorf("5/s with budget 5 warned: %s", w)
	}
}

func TestLoadHTTPNonLoopbackAuthGuard(t *testing.T) {
	// Non-loopback without token and without --allow-unauthenticated must fail.
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "[::]:8080", "192.168.1.10:8080"} {
		t.Run("reject_"+addr, func(t *testing.T) {
			_, err := Load([]string{"--transport=http", "--addr=" + addr}, func(string) string { return "" })
			if err == nil {
				t.Fatalf("expected error for non-loopback addr %q without auth token", addr)
			}
		})
	}

	// Loopback addresses work without auth token.
	for _, addr := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		t.Run("allow_loopback_"+addr, func(t *testing.T) {
			if _, err := Load([]string{"--transport=http", "--addr=" + addr}, func(string) string { return "" }); err != nil {
				t.Fatalf("unexpected error for loopback addr %q: %v", addr, err)
			}
		})
	}

	// Non-loopback works with TDX_MCP_AUTH_TOKEN.
	if _, err := Load([]string{"--transport=http", "--addr=0.0.0.0:8080"}, func(k string) string {
		if k == "TDX_MCP_AUTH_TOKEN" {
			return "secret"
		}
		return ""
	}); err != nil {
		t.Fatalf("unexpected error with auth token: %v", err)
	}

	// Non-loopback works with explicit --allow-unauthenticated.
	if _, err := Load([]string{"--transport=http", "--addr=0.0.0.0:8080", "--allow-unauthenticated"}, func(string) string { return "" }); err != nil {
		t.Fatalf("unexpected error with --allow-unauthenticated: %v", err)
	}
}

func TestTimeoutWarning(t *testing.T) {
	for d, want := range map[time.Duration]bool{DefaultTimeout: false, 40 * time.Second: false, 41 * time.Second: true} {
		if got := (&Config{Timeout: d}).TimeoutWarning() != ""; got != want {
			t.Errorf("timeout %s: warning = %v, want %v", d, got, want)
		}
	}
}

func TestLoadHelp(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		_, err := Load([]string{arg}, env(nil))
		var help *HelpError
		if !errors.As(err, &help) || !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("%s: err = %v, want *HelpError wrapping flag.ErrHelp", arg, err)
		}
		for _, want := range []string{"Usage: tdx-mcp", "-rate-limit", "-transport", "TDX_CLIENT_ID"} {
			if !strings.Contains(help.Usage, want) {
				t.Errorf("%s: usage lacks %q:\n%s", arg, want, help.Usage)
			}
		}
	}
	if _, err := Load([]string{"--nope"}, env(nil)); err == nil || !strings.Contains(err.Error(), "--help") {
		t.Errorf("unknown flag: err = %v, want a hint to run --help", err)
	}
}
