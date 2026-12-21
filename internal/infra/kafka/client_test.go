package kafka_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func TestPublisherTimesOutWithoutBrokerResponse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	client, err := kafka.NewClient([]string{listener.Addr().String()}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	records := kafka.NewPublisher(client, 25*time.Millisecond, testPolicy(t))
	publisher, err := kafka.NewTripEventsPublisher(records, "trip.events.v1",
		tracenoop.NewTracerProvider().Tracer("test"), metricnoop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	err = publisher.Publish(t.Context(), model.OutboxEvent{Payload: []byte("{}"), EventType: model.TripCompletedEventType})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("publish error = %v, want deadline exceeded", err)
	}
}
