package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/metric"
)

type consumerLagReader interface {
	CountLag(context.Context) (int64, error)
}

func ObserveConsumerLag(meter metric.Meter, reader consumerLagReader) error {
	lag, err := meter.Int64ObservableGauge("tripgo.consumer.lag", metric.WithUnit("{message}"), metric.WithDescription("Consumer group lag across command topic partitions"))
	if err != nil {
		return fmt.Errorf("create consumer lag metric: %w", err)
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		count, err := reader.CountLag(ctx)
		if err != nil {
			return fmt.Errorf("observe consumer lag: %w", err)
		}
		observer.ObserveInt64(lag, count)
		return nil
	}, lag)
	if err != nil {
		return fmt.Errorf("register consumer lag callback: %w", err)
	}
	return nil
}
