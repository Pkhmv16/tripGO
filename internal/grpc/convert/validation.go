package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

func TripID(value string) error {
	if _, err := uuid.Parse(value); err != nil {
		return &trip.ValidationError{Field: "trip_id", Reason: "must be a UUID"}
	}
	return nil
}

func Time(value *timestamppb.Timestamp, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, &trip.ValidationError{Field: field, Reason: "must be a valid timestamp"}
	}
	result := value.AsTime()
	return &result, nil
}
