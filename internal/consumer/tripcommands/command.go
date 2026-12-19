package tripcommands

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

type coordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type command struct {
	CommandID  string        `json:"command_id"`
	UserID     trip.UserId   `json:"user_id"`
	DriverID   trip.DriverId `json:"driver_id"`
	StartPoint *coordinates  `json:"start_point"`
	EndPoint   *coordinates  `json:"end_point"`
	Price      *int64        `json:"price"`
	IssuedAt   time.Time     `json:"issued_at"`
}

func decode(data []byte) (string, model.CreateTripParams, error) {
	var current command
	if err := json.Unmarshal(data, &current); err != nil {
		return "", model.CreateTripParams{}, fmt.Errorf("decode command: %w", err)
	}
	if current.StartPoint == nil || current.EndPoint == nil || current.StartPoint.Latitude == nil || current.StartPoint.Longitude == nil || current.EndPoint.Latitude == nil || current.EndPoint.Longitude == nil || current.Price == nil || current.IssuedAt.IsZero() {
		return "", model.CreateTripParams{}, &trip.ValidationError{Field: "command", Reason: "required fields are missing"}
	}
	return current.CommandID, model.CreateTripParams{
		UserId: current.UserID, DriverId: current.DriverID,
		StartLatitude: *current.StartPoint.Latitude, StartLongitude: *current.StartPoint.Longitude,
		EndLatitude: *current.EndPoint.Latitude, EndLongitude: *current.EndPoint.Longitude, Price: *current.Price,
	}, nil
}
