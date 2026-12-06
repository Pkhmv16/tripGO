package model

import (
	"github.com/google/uuid"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

type CreateTripParams struct {
	UserId         trip.UserId
	DriverId       trip.DriverId
	StartLatitude  float64
	StartLongitude float64
	EndLatitude    float64
	EndLongitude   float64
	Price          int64
	IdempotencyKey *string `json:"-"`
}

func (p CreateTripParams) Validate() error {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"user_id", string(p.UserId)}, {"driver_id", string(p.DriverId)},
	} {
		id, err := uuid.Parse(field.value)
		if err != nil || id == uuid.Nil {
			return &trip.ValidationError{Field: field.name, Reason: "must be a non-zero UUID"}
		}
	}
	for _, point := range []struct {
		name      string
		latitude  float64
		longitude float64
	}{
		{"start_point", p.StartLatitude, p.StartLongitude},
		{"end_point", p.EndLatitude, p.EndLongitude},
	} {
		if !(point.latitude >= -90 && point.latitude <= 90) {
			return &trip.ValidationError{Field: point.name + ".latitude", Reason: "must be between -90 and 90"}
		}
		if !(point.longitude >= -180 && point.longitude <= 180) {
			return &trip.ValidationError{Field: point.name + ".longitude", Reason: "must be between -180 and 180"}
		}
	}
	if p.Price < 0 {
		return &trip.ValidationError{Field: "price", Reason: "must be non-negative"}
	}
	return nil
}
