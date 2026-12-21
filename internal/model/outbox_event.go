package model

import (
	"encoding/json"
	"fmt"
	"time"
)

type OutboxEvent struct {
	ID            string
	AggregateType string
	AggregateID   string
	EventType     string
	Payload       json.RawMessage
	CreatedAt     time.Time
	PublishedAt   *time.Time
	Attempts      int
	NextAttemptAt time.Time
	LastError     *string
}

func NewTripCompletedOutboxEvent(event TripCompletedEvent) (OutboxEvent, error) {
	event.StartedAt = event.StartedAt.UTC()
	event.FinishedAt = event.FinishedAt.UTC()
	event.OccurredAt = event.OccurredAt.UTC()
	payload, err := json.Marshal(event)
	if err != nil {
		return OutboxEvent{}, fmt.Errorf("encode trip completed event: %w", err)
	}
	return OutboxEvent{
		ID:            event.EventID,
		AggregateType: "trip",
		AggregateID:   string(event.TripID),
		EventType:     event.EventType,
		Payload:       payload,
	}, nil
}
