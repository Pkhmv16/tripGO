package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func TestPublishTripCompleted(t *testing.T) {
	local := time.Date(2026, 12, 6, 15, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	event := model.TripCompletedEvent{
		EventID: "9f1d2c8e-4b3a-4c1f-8e2d-77c0b5a1e934", EventType: model.TripCompletedEventType,
		TripID: "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111", UserID: "5cb72c04-7650-45c9-a79b-bcdba0631e0c",
		DriverID: "8860b315-ec86-42eb-a17c-7c163d721ff5", Price: 1450,
		StartedAt: local, FinishedAt: local.Add(time.Minute), OccurredAt: local.Add(2 * time.Minute),
	}
	stored, err := model.NewTripCompletedOutboxEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	brokerErr := errors.New("broker unavailable")
	tests := []struct {
		name       string
		produceErr error
	}{
		{name: "success"},
		{name: "broker failure", produceErr: brokerErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := NewMockproducer(gomock.NewController(t))
			client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, records ...*kgo.Record) kgo.ProduceResults {
					deadline, ok := ctx.Deadline()
					if !ok || time.Until(deadline) > time.Second {
						t.Error("publish context has no bounded deadline")
					}
					if len(records) != 1 {
						t.Fatalf("records = %d, want 1", len(records))
					}
					record := records[0]
					if record.Topic != "trip.events.v1" || string(record.Key) != string(event.TripID) {
						t.Fatalf("unexpected topic or key: %s, %s", record.Topic, record.Key)
					}
					headers := make(map[string]string, len(record.Headers))
					for _, header := range record.Headers {
						headers[header.Key] = string(header.Value)
					}
					if headers["event_type"] != event.EventType || headers["event_id"] != event.EventID || headers["content-type"] != "application/json" {
						t.Fatalf("headers = %v", headers)
					}
					var body map[string]any
					if err := json.Unmarshal(record.Value, &body); err != nil {
						t.Fatal(err)
					}
					want := map[string]any{
						"event_id": event.EventID, "event_type": model.TripCompletedEventType,
						"trip_id": string(event.TripID), "user_id": string(event.UserID), "driver_id": string(event.DriverID),
						"price": float64(1450), "started_at": "2026-12-06T12:00:00Z",
						"finished_at": "2026-12-06T12:01:00Z", "occurred_at": "2026-12-06T12:02:00Z",
					}
					if !reflect.DeepEqual(body, want) {
						t.Fatalf("body = %v, want %v", body, want)
					}
					return kgo.ProduceResults{{Record: record, Err: tt.produceErr}}
				})
			records := kafka.NewPublisher(client, time.Second, testPolicy(t))
			publisher, err := kafka.NewTripEventsPublisher(records, "trip.events.v1",
				tracenoop.NewTracerProvider().Tracer("test"), metricnoop.NewMeterProvider().Meter("test"))
			if err != nil {
				t.Fatal(err)
			}
			if err := publisher.Publish(t.Context(), stored); !errors.Is(err, tt.produceErr) {
				t.Fatalf("publish error = %v, want %v", err, tt.produceErr)
			}
		})
	}
}
