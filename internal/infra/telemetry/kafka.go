package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/metric"
)

func ObserveConsumerLag(meter metric.Meter, latest func() (int64, bool)) error {
	lag, err := meter.Int64ObservableGauge("tripgo.consumer.lag", metric.WithUnit("{message}"), metric.WithDescription("Consumer group lag across command topic partitions"))
	if err != nil {
		return fmt.Errorf("create consumer lag metric: %w", err)
	}
	_, err = meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		if count, ok := latest(); ok {
			observer.ObserveInt64(lag, count)
		}
		return nil
	}, lag)
	if err != nil {
		return fmt.Errorf("register consumer lag callback: %w", err)
	}
	return nil
}
