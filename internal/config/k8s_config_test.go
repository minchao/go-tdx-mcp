package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadKubernetesOptions(t *testing.T) {
	cfg, err := Load(nil, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Load() defaults error: %v", err)
	}
	if cfg.LogFormat != LogFormatText || cfg.DisableLocalhostProtection || cfg.ShutdownDelay != 0 || cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Fatalf("unexpected defaults: format=%q disableLP=%v delay=%v timeout=%v",
			cfg.LogFormat, cfg.DisableLocalhostProtection, cfg.ShutdownDelay, cfg.ShutdownTimeout)
	}

	env := map[string]string{
		"TDX_MCP_LOG_FORMAT":                   "JSON",
		"TDX_MCP_DISABLE_LOCALHOST_PROTECTION": "true",
		"TDX_MCP_SHUTDOWN_DELAY":               "5s",
		"TDX_MCP_SHUTDOWN_TIMEOUT":             "20s",
	}
	cfg, err = Load(nil, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("Load() env error: %v", err)
	}
	if cfg.LogFormat != LogFormatJSON || !cfg.DisableLocalhostProtection || cfg.ShutdownDelay != 5*time.Second || cfg.ShutdownTimeout != 20*time.Second {
		t.Fatalf("env not applied: format=%q disableLP=%v delay=%v timeout=%v",
			cfg.LogFormat, cfg.DisableLocalhostProtection, cfg.ShutdownDelay, cfg.ShutdownTimeout)
	}

	cfg, err = Load([]string{"--log-format=text", "--disable-localhost-protection=false", "--shutdown-delay=3s", "--shutdown-timeout=7s"}, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("Load() flags error: %v", err)
	}
	if cfg.LogFormat != LogFormatText || cfg.DisableLocalhostProtection || cfg.ShutdownDelay != 3*time.Second || cfg.ShutdownTimeout != 7*time.Second {
		t.Fatalf("flags did not override env: format=%q disableLP=%v delay=%v timeout=%v",
			cfg.LogFormat, cfg.DisableLocalhostProtection, cfg.ShutdownDelay, cfg.ShutdownTimeout)
	}
}

func TestLoadKubernetesOptionsValidation(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{name: "bad log format", args: []string{"--log-format=yaml"}, wantErr: "invalid log-format"},
		{name: "negative delay", args: []string{"--shutdown-delay=-1s"}, wantErr: "shutdown-delay must not be negative"},
		{name: "zero timeout", args: []string{"--shutdown-timeout=0s"}, wantErr: "shutdown-timeout must be positive"},
		{name: "bad delay env", env: map[string]string{"TDX_MCP_SHUTDOWN_DELAY": "5"}, wantErr: "TDX_MCP_SHUTDOWN_DELAY"},
		{name: "bad bool env", env: map[string]string{"TDX_MCP_DISABLE_LOCALHOST_PROTECTION": "yes"}, wantErr: "TDX_MCP_DISABLE_LOCALHOST_PROTECTION"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.args, func(k string) string { return tt.env[k] })
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}
