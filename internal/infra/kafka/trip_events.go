package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Pkhmv16/tripGO/internal/model"
)

type TripEventsPublisher struct {
	client    producer
	topic     string
	timeout   time.Duration
	tracer    trace.Tracer
	published metric.Int64Counter
	duration  metric.Float64Histogram
}

func NewTripEventsPublisher(client producer, topic string, timeout time.Duration, tracer trace.Tracer, meter metric.Meter) (*TripEventsPublisher, error) {
	published, err := meter.Int64Counter("tripgo.events.published")
	if err != nil {
		return nil, fmt.Errorf("create events published metric: %w", err)
	}
	duration, err := meter.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create publish duration metric: %w", err)
	}
	return &TripEventsPublisher{client: client, topic: topic, timeout: timeout, tracer: tracer, published: published, duration: duration}, nil
}

func (p *TripEventsPublisher) PublishTripCompleted(ctx context.Context, event model.TripCompletedEvent) (err error) {
	ctx, span := p.tracer.Start(ctx, "publish", trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.destination.name", p.topic)))
	defer span.End()
	started := time.Now()
	defer func() {
		result := "ok"
		if err != nil {
			result = "error"
			span.RecordError(err)
			span.SetStatus(codes.Error, "event publish failed")
		}
		p.published.Add(ctx, 1, metric.WithAttributes(attribute.String("event_type", event.EventType), attribute.String("result", result)))
		p.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(attribute.String("messaging.destination.name", p.topic)))
	}()
	event.StartedAt = event.StartedAt.UTC()
	event.FinishedAt = event.FinishedAt.UTC()
	event.OccurredAt = event.OccurredAt.UTC()
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode trip completed event: %w", err)
	}
	headers := []kgo.RecordHeader{
		{Key: "event_type", Value: []byte(event.EventType)},
		{Key: "event_id", Value: []byte(event.EventID)},
		{Key: "content-type", Value: []byte("application/json")},
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	for key, value := range carrier {
		headers = append(headers, kgo.RecordHeader{Key: key, Value: []byte(value)})
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	err = p.client.ProduceSync(ctx, &kgo.Record{Topic: p.topic, Key: []byte(event.TripID), Value: payload, Headers: headers}).FirstErr()
	if err != nil {
		return fmt.Errorf("publish trip completed event: %w", err)
	}
	return nil
}
