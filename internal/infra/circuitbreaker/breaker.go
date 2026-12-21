package circuitbreaker

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrOpen = errors.New("circuit breaker is open")

type State string

const (
	Closed   State = "closed"
	Open     State = "open"
	HalfOpen State = "half-open"
)

type Options struct {
	IsFailure    func(error) bool
	OnTransition func(context.Context, State, State)
}

type Breaker struct {
	options          Options
	mu               sync.Mutex
	failureThreshold int
	openDuration     time.Duration
	successThreshold int
	state            State
	generation       uint64
	retryAt          time.Time
	failures         int
	successes        int
	inFlight         int
}

func New(failureThreshold int, openDuration time.Duration, successThreshold int, options Options) (*Breaker, error) {
	if failureThreshold <= 0 || openDuration <= 0 || successThreshold <= 0 {
		return nil, errors.New("circuit breaker thresholds and open duration must be positive")
	}
	return &Breaker{
		options:          options,
		failureThreshold: failureThreshold,
		openDuration:     openDuration,
		successThreshold: successThreshold,
		state:            Closed,
	}, nil
}

func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

func (b *Breaker) Do(ctx context.Context, call func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	generation, allowed := b.acquire(ctx)
	if !allowed {
		return ErrOpen
	}
	success, ignored := false, false
	defer func() { b.complete(ctx, generation, success, ignored) }()
	err := call(ctx)
	success = err == nil
	ignored = errors.Is(err, context.Canceled) || (err != nil && b.options.IsFailure != nil && !b.options.IsFailure(err))
	return err
}

func (b *Breaker) acquire(ctx context.Context) (uint64, bool) {
	b.mu.Lock()
	defer b.unlockAndObserve(ctx, b.state)
	if b.state == Open {
		if time.Now().Before(b.retryAt) {
			return 0, false
		}
		b.transitionLocked(HalfOpen)
	}
	if b.state == HalfOpen {
		if b.successes+b.inFlight >= b.successThreshold {
			return 0, false
		}
		b.inFlight++
	}
	return b.generation, true
}

func (b *Breaker) complete(ctx context.Context, generation uint64, success, ignored bool) {
	b.mu.Lock()
	defer b.unlockAndObserve(ctx, b.state)
	if generation != b.generation {
		return
	}
	if b.state == HalfOpen {
		b.inFlight--
	}
	if ignored {
		return
	}
	if !success {
		b.failures++
		if b.state == HalfOpen || b.failures >= b.failureThreshold {
			b.transitionLocked(Open)
		}
		return
	}
	b.failures = 0
	if b.state == HalfOpen {
		b.successes++
		if b.successes >= b.successThreshold {
			b.transitionLocked(Closed)
		}
	}
}

func (b *Breaker) unlockAndObserve(ctx context.Context, from State) {
	to := b.state
	b.mu.Unlock()
	if from != to && b.options.OnTransition != nil {
		b.options.OnTransition(ctx, from, to)
	}
}

func (b *Breaker) transitionLocked(state State) {
	b.state = state
	b.generation++
	b.failures, b.successes, b.inFlight = 0, 0, 0
	if state == Open {
		b.retryAt = time.Now().Add(b.openDuration)
	}
}
