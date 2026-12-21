package retry

import (
	"context"
	"errors"
	"time"
)

type Decision struct {
	Retry      bool
	RetryAfter *time.Duration
}

type Policy struct {
	Backoff     Backoff
	MaxAttempts int
	Classify    func(error) Decision
	CanRetry    func() bool
	Observe     func(context.Context, string)
}

func (p Policy) observe(ctx context.Context, outcome string) {
	if p.Observe != nil {
		p.Observe(ctx, outcome)
	}
}

func (p Policy) Do(ctx context.Context, operation func(context.Context) error) error {
	if p.MaxAttempts < 1 || p.Backoff.initial <= 0 || p.Classify == nil {
		return errors.New("invalid retry policy")
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 0 {
			p.observe(ctx, "retry")
		}
		err := operation(ctx)
		if err == nil {
			p.observe(ctx, "success")
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		decision := p.Classify(err)
		if !decision.Retry {
			return err
		}
		if attempt+1 == p.MaxAttempts {
			p.observe(ctx, "exhausted")
			return err
		}
		if p.CanRetry != nil && !p.CanRetry() {
			return err
		}
		if err := wait(ctx, p.delay(attempt, decision)); err != nil {
			return err
		}
	}
}

func (p Policy) delay(attempt int, decision Decision) time.Duration {
	if decision.RetryAfter != nil && *decision.RetryAfter >= 0 {
		return *decision.RetryAfter
	}
	return p.Backoff.Delay(attempt)
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
