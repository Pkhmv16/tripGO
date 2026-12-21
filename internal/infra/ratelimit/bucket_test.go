package ratelimit_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/goleak"

	"github.com/Pkhmv16/tripGO/internal/infra/ratelimit"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func newBucket(t *testing.T, rps, burst int) *ratelimit.Bucket {
	t.Helper()
	b, err := ratelimit.NewBucket(rps, burst, "test", metricnoop.Int64Counter{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func take(t *testing.T, b *ratelimit.Bucket) {
	t.Helper()
	if err := b.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket(t, 10, 1)
		take(t, b)
		start := time.Now()
		for i := 1; i <= 10; i++ {
			take(t, b)
			if elapsed := time.Since(start); elapsed != time.Duration(i)*100*time.Millisecond {
				t.Fatalf("token %d received after %v", i, elapsed)
			}
		}
	})
}

func TestBurstAndRefillCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket(t, 10, 3)
		for range 2 {
			start := time.Now()
			for range 3 {
				take(t, b)
			}
			if time.Since(start) != 0 {
				t.Fatal("burst was delayed")
			}
			time.Sleep(40 * time.Millisecond)
			take(t, b)
			if elapsed := time.Since(start); elapsed != 100*time.Millisecond {
				t.Fatalf("fourth token after %v", elapsed)
			}
			time.Sleep(time.Minute)
		}
	})
}

func TestConcurrentWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket(t, 10, 4)
		var wg sync.WaitGroup
		var allowed atomic.Int32
		for range 100 {
			wg.Go(func() {
				if err := b.Wait(t.Context()); err != nil {
					t.Error(err)
					return
				}
				allowed.Add(1)
			})
		}
		synctest.Wait()
		if got := allowed.Load(); got != 4 {
			t.Fatalf("initial burst = %d, want 4", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := allowed.Load(); got != 14 {
			t.Fatalf("allowed after 1s = %d, want 14", got)
		}
		wg.Wait()
		if got := allowed.Load(); got != 100 {
			t.Fatalf("finished = %d, want 100", got)
		}
	})
}

func TestCancelWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket(t, 1, 1)
		take(t, b)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		time.AfterFunc(time.Millisecond, cancel)
		if err := b.Wait(ctx); !errors.Is(err, context.Canceled) || time.Since(start) != time.Millisecond {
			t.Fatalf("wait returned %v after %v", err, time.Since(start))
		}
		take(t, b)
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("canceled waiter consumed a token, elapsed %v", elapsed)
		}
	})
}

func TestInvalidLimits(t *testing.T) {
	for _, tt := range []struct{ rps, burst int }{{0, 1}, {1, 0}, {-1, 1}, {1, -1}} {
		if _, err := ratelimit.NewBucket(tt.rps, tt.burst, "test", metricnoop.Int64Counter{}); err == nil {
			t.Fatalf("accepted invalid limits %+v", tt)
		}
	}
}
