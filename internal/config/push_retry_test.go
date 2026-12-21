package config

import (
	"testing"
	"time"
)

func TestPushRetryConfig(t *testing.T) {
	const (
		multiplier = "PUSH_BACKOFF_MULTIPLIER"
		jitter     = "PUSH_BACKOFF_JITTER"
	)
	for _, name := range []string{
		"PUSH_RETRY_MAX_ATTEMPTS", "PUSH_BACKOFF_INITIAL", "PUSH_BACKOFF_MAX",
		multiplier, jitter,
	} {
		t.Setenv(name, "")
	}
	var cfg RetryConfig
	if err := cfg.load("PUSH"); err != nil {
		t.Fatal(err)
	}
	if cfg.MaxAttempts != 3 || cfg.Initial != 100*time.Millisecond ||
		cfg.Max != 2*time.Second || cfg.Multiplier != 2 || cfg.Jitter != 0.2 {
		t.Fatal("unexpected push retry defaults")
	}
	for _, tt := range []struct{ key, value string }{
		{"PUSH_RETRY_MAX_ATTEMPTS", "0"},
		{"PUSH_BACKOFF_INITIAL", "-1ms"},
		{"PUSH_BACKOFF_MAX", "50ms"},
		{multiplier, "0.5"},
		{multiplier, "Inf"},
		{jitter, "NaN"},
		{jitter, "1.1"},
	} {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			var invalid RetryConfig
			if err := invalid.load("PUSH"); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
