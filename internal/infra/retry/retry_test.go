package retry_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"

	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func newPolicy(t *testing.T) retry.Policy {
	t.Helper()
	b, err := retry.NewBackoff(time.Second, 4*time.Second, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	return retry.Policy{
		Backoff: b, MaxAttempts: 3,
		Classify: func(error) retry.Decision { return retry.Decision{Retry: true} },
	}
}

func TestPolicyDo(t *testing.T) {
	temporary := errors.New("unavailable")
	permanent := errors.New("invalid argument")
	limited := errors.New("rate limited")
	after := 7 * time.Second
	for _, tt := range []struct {
		name    string
		results []error
		calls   []time.Duration
		wantErr error
	}{
		{"success", []error{nil}, []time.Duration{0}, nil},
		{"permanent", []error{permanent}, []time.Duration{0}, permanent},
		{"recovered", []error{temporary, temporary, nil}, []time.Duration{0, time.Second, 3 * time.Second}, nil},
		{"limit", []error{temporary, temporary, temporary}, []time.Duration{0, time.Second, 3 * time.Second}, temporary},
		{"retry after", []error{limited, nil}, []time.Duration{0, after}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPolicy(t)
				p.Classify = func(err error) retry.Decision {
					if errors.Is(err, limited) {
						return retry.Decision{Retry: true, RetryAfter: &after}
					}
					return retry.Decision{Retry: errors.Is(err, temporary)}
				}
				start := time.Now()
				var calls []time.Duration
				err := p.Do(t.Context(), func(context.Context) error {
					if len(calls) >= len(tt.results) {
						t.Fatal("unexpected extra attempt")
					}
					calls = append(calls, time.Since(start))
					return tt.results[len(calls)-1]
				})
				if !errors.Is(err, tt.wantErr) || !slices.Equal(calls, tt.calls) || time.Since(start) != tt.calls[len(tt.calls)-1] {
					t.Fatalf("calls %v, elapsed %v, err %v, want calls %v, err %v", calls, time.Since(start), err, tt.calls, tt.wantErr)
				}
			})
		})
	}
}

func TestCanceledBeforeFirstAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := newPolicy(t).Do(ctx, func(context.Context) error {
		t.Fatal("unexpected attempt")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestCancelDuringAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := newPolicy(t).Do(ctx, func(context.Context) error {
		cancel()
		return errors.New("temporary")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestInvalidAttempts(t *testing.T) {
	p := newPolicy(t)
	p.MaxAttempts = 0
	err := p.Do(t.Context(), func(context.Context) error {
		t.Fatal("unexpected attempt")
		return nil
	})
	if err == nil {
		t.Fatal("expected invalid policy error")
	}
}

func TestCancelDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		p := newPolicy(t)
		start := time.Now()
		calls := 0
		time.AfterFunc(time.Millisecond, cancel)
		err := p.Do(ctx, func(context.Context) error {
			calls++
			return errors.New("temporary")
		})
		if !errors.Is(err, context.Canceled) || calls != 1 || time.Since(start) != time.Millisecond {
			t.Fatalf("calls %d, elapsed %v, err %v", calls, time.Since(start), err)
		}
	})
}

func TestSharedDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		calls := 0
		err := newPolicy(t).Do(ctx, func(context.Context) error {
			calls++
			return errors.New("temporary")
		})
		if !errors.Is(err, context.DeadlineExceeded) || calls != 2 || time.Since(start) != 2*time.Second {
			t.Fatalf("calls %d, elapsed %v, err %v", calls, time.Since(start), err)
		}
	})
}
