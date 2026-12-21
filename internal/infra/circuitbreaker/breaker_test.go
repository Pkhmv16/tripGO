package circuitbreaker_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"

	"github.com/Pkhmv16/tripGO/internal/infra/circuitbreaker"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var errUnavailable = errors.New("unavailable")

func newBreaker(t *testing.T) *circuitbreaker.Breaker {
	t.Helper()
	b, err := circuitbreaker.New(2, time.Second, 2, circuitbreaker.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func attempt(t *testing.T, b *circuitbreaker.Breaker, result error, want circuitbreaker.State) {
	t.Helper()
	called := false
	err := b.Do(t.Context(), func(context.Context) error {
		called = true
		return result
	})
	if !called || !errors.Is(err, result) || b.State() != want {
		t.Fatalf("called=%v, err=%v, state=%s, want err=%v, state=%s", called, err, b.State(), result, want)
	}
}

func rejected(t *testing.T, b *circuitbreaker.Breaker) {
	t.Helper()
	start := time.Now()
	err := b.Do(t.Context(), func(context.Context) error {
		t.Fatal("rejected request reached the service")
		return nil
	})
	if !errors.Is(err, circuitbreaker.ErrOpen) || time.Since(start) != 0 {
		t.Fatalf("expected immediate rejection, got %v after %v", err, time.Since(start))
	}
}

func openBreaker(t *testing.T) *circuitbreaker.Breaker {
	t.Helper()
	b := newBreaker(t)
	attempt(t, b, errUnavailable, circuitbreaker.Closed)
	attempt(t, b, errUnavailable, circuitbreaker.Open)
	return b
}

func TestFullCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := openBreaker(t)
		rejected(t, b)
		time.Sleep(time.Second - time.Nanosecond)
		rejected(t, b)
		time.Sleep(time.Nanosecond)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		attempt(t, b, nil, circuitbreaker.Closed)
		attempt(t, b, errUnavailable, circuitbreaker.Closed)
	})
}

func TestFailedProbeRestartsCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := openBreaker(t)
		time.Sleep(time.Second)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		attempt(t, b, errUnavailable, circuitbreaker.Open)
		rejected(t, b)
		time.Sleep(time.Second)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		attempt(t, b, nil, circuitbreaker.Closed)
	})
}

func TestSuccessResetsFailureCount(t *testing.T) {
	b := newBreaker(t)
	attempt(t, b, errUnavailable, circuitbreaker.Closed)
	attempt(t, b, nil, circuitbreaker.Closed)
	attempt(t, b, errUnavailable, circuitbreaker.Closed)
}

func startProbe(t *testing.T, b *circuitbreaker.Breaker) (chan<- struct{}, <-chan error) {
	t.Helper()
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- b.Do(t.Context(), func(context.Context) error {
			<-release
			return nil
		})
	}()
	synctest.Wait()
	return release, done
}

func TestConcurrentProbeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := openBreaker(t)
		time.Sleep(time.Second)
		release, done := startProbe(t, b)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		rejected(t, b)
		close(release)
		if err := <-done; err != nil || b.State() != circuitbreaker.Closed {
			t.Fatalf("last probe returned %v, state=%s", err, b.State())
		}
	})
}

func TestLateSuccessAfterReopening(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := openBreaker(t)
		time.Sleep(time.Second)
		release, done := startProbe(t, b)
		attempt(t, b, errUnavailable, circuitbreaker.Open)
		time.Sleep(time.Second)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		close(release)
		if err := <-done; err != nil || b.State() != circuitbreaker.HalfOpen {
			t.Fatalf("late success returned %v, state=%s", err, b.State())
		}
		attempt(t, b, nil, circuitbreaker.Closed)
	})
}

func TestCanceledBeforeCall(t *testing.T) {
	b := newBreaker(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := b.Do(ctx, func(context.Context) error {
		t.Fatal("canceled request reached the service")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
}

func TestCanceledProbeReleasesSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := openBreaker(t)
		time.Sleep(time.Second)
		attempt(t, b, context.Canceled, circuitbreaker.HalfOpen)
		attempt(t, b, nil, circuitbreaker.HalfOpen)
		attempt(t, b, nil, circuitbreaker.Closed)
	})
}

func TestInvalidSettings(t *testing.T) {
	for _, tt := range []struct {
		failures  int
		pause     time.Duration
		successes int
	}{
		{0, time.Second, 1},
		{1, 0, 1},
		{1, time.Second, -1},
	} {
		if _, err := circuitbreaker.New(tt.failures, tt.pause, tt.successes, circuitbreaker.Options{}); err == nil {
			t.Errorf("accepted invalid settings %+v", tt)
		}
	}
}
