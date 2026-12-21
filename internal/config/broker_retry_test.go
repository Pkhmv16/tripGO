package config

import (
	"testing"
	"time"
)

func TestBrokerRetryConfig(t *testing.T) {
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("BROKER_RETRY_MAX_ATTEMPTS", "5")
	t.Setenv("BROKER_BACKOFF_INITIAL", "25ms")
	t.Setenv("BROKER_BACKOFF_MAX", "750ms")
	t.Setenv("BROKER_BACKOFF_MULTIPLIER", "1.5")
	t.Setenv("BROKER_BACKOFF_JITTER", "0.1")
	t.Setenv("PUSH_RETRY_MAX_ATTEMPTS", "2")
	var cfg Config
	if err := cfg.loadKafka(); err != nil {
		t.Fatal(err)
	}
	want := RetryConfig{MaxAttempts: 5, Initial: 25 * time.Millisecond, Max: 750 * time.Millisecond, Multiplier: 1.5, Jitter: 0.1}
	if cfg.BrokerRetry != want {
		t.Fatalf("broker retry = %+v, want %+v", cfg.BrokerRetry, want)
	}
}
