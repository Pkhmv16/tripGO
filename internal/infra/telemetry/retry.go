package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func NewRetryObserver(meter metric.Meter, operation string) (func(context.Context, string), error) {
	attempts, err := meter.Int64Counter("tripgo.retry.attempts")
	if err != nil {
		return nil, fmt.Errorf("create retry attempts metric: %w", err)
	}
	return func(ctx context.Context, outcome string) {
		attempts.Add(ctx, 1, metric.WithAttributes(
			attribute.String("operation", operation),
			attribute.String("outcome", outcome),
		))
	}, nil
}
