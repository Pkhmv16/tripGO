package retry

import (
	"math"
	"testing"
	"time"
)

func TestBackoffDelay(t *testing.T) {
	b, err := NewBackoff(100*time.Millisecond, time.Second, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	for attempt, ms := range []time.Duration{100, 200, 400, 800, 1000, 1000} {
		if got := b.Delay(attempt); got != ms*time.Millisecond {
			t.Errorf("attempt %d: got %v, want %v", attempt, got, ms*time.Millisecond)
		}
	}
}

func TestBackoffJitter(t *testing.T) {
	b, err := NewBackoff(100*time.Millisecond, time.Second, 2, 0.2)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		attempt int
		sample  float64
		want    time.Duration
	}{
		{0, 0, 80 * time.Millisecond},
		{0, 0.5, 100 * time.Millisecond},
		{0, 1, 120 * time.Millisecond},
		{1, 0.75, 220 * time.Millisecond},
		{4, 1, time.Second},
		{10000, 0, 800 * time.Millisecond},
	} {
		if got := b.delay(tt.attempt, tt.sample); got != tt.want {
			t.Errorf("attempt %d, sample %v: got %v, want %v", tt.attempt, tt.sample, got, tt.want)
		}
	}
}

func TestInvalidBackoff(t *testing.T) {
	for _, tt := range []struct {
		initial, limit     time.Duration
		multiplier, jitter float64
	}{
		{0, time.Second, 2, 0},
		{time.Second, time.Millisecond, 2, 0},
		{time.Second, time.Second, 0.5, 0},
		{time.Second, time.Second, math.Inf(1), 0},
		{time.Second, time.Second, 2, -0.1},
		{time.Second, time.Second, 2, 1.1},
		{time.Second, time.Second, 2, math.NaN()},
	} {
		if _, err := NewBackoff(tt.initial, tt.limit, tt.multiplier, tt.jitter); err == nil {
			t.Errorf("accepted invalid backoff: %+v", tt)
		}
	}
}
