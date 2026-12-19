package model

import (
	"time"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

const TripCompletedEventType = "trip.completed"

type TripCompletedEvent struct {
	EventID    string        `json:"event_id"`
	EventType  string        `json:"event_type"`
	TripID     trip.TripId   `json:"trip_id"`
	UserID     trip.UserId   `json:"user_id"`
	DriverID   trip.DriverId `json:"driver_id"`
	Price      int64         `json:"price"`
	StartedAt  time.Time     `json:"started_at"`
	FinishedAt time.Time     `json:"finished_at"`
	OccurredAt time.Time     `json:"occurred_at"`
}
