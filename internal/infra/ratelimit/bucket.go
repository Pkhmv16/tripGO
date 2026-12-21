package ratelimit

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Bucket struct {
	mu        sync.Mutex
	rate      float64
	capacity  float64
	tokens    float64
	last      time.Time
	operation string
	decisions metric.Int64Counter
}

func NewBucket(rps, burst int, operation string, decisions metric.Int64Counter) (*Bucket, error) {
	if rps <= 0 || burst <= 0 {
		return nil, errors.New("rate and burst must be positive")
	}
	return &Bucket{
		rate:      float64(rps),
		capacity:  float64(burst),
		tokens:    float64(burst),
		last:      time.Now(),
		operation: operation,
		decisions: decisions,
	}, nil
}

func (b *Bucket) take() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()
	b.tokens = min(b.capacity, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return 0
	}
	return time.Duration(math.Ceil((1 - b.tokens) * float64(time.Second) / b.rate))
}

func (b *Bucket) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delay := b.take()
	result := "allowed"
	if delay > 0 {
		result = "throttled"
	}
	b.decisions.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", b.operation), attribute.String("result", result)))
	for delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
			if err := ctx.Err(); err != nil {
				return err
			}
			delay = b.take()
		}
	}
	return nil
}
