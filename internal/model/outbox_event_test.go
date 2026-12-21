package model_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Pkhmv16/tripGO/internal/model"
)

func TestNewTripCompletedOutboxEvent(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	event := model.TripCompletedEvent{
		EventID: "event", EventType: model.TripCompletedEventType, TripID: "trip-id",
		UserID: "user", DriverID: "driver", Price: 1450,
		StartedAt: start, FinishedAt: start.Add(time.Hour), OccurredAt: start.Add(time.Hour),
	}
	record, err := model.NewTripCompletedOutboxEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	if record.ID != event.EventID || record.AggregateType != "trip" ||
		record.AggregateID != string(event.TripID) || record.EventType != event.EventType {
		t.Fatalf("unexpected outbox metadata: %+v", record)
	}
	var got model.TripCompletedEvent
	if err := json.Unmarshal(record.Payload, &got); err != nil {
		t.Fatal(err)
	}
	event.StartedAt = start.UTC()
	event.FinishedAt = event.FinishedAt.UTC()
	event.OccurredAt = event.OccurredAt.UTC()
	if got != event {
		t.Fatalf("payload = %+v, want %+v", got, event)
	}
}
