package model

import (
	"time"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

type PositionFilter struct {
	From  *time.Time
	To    *time.Time
	Limit int32
}

func (f PositionFilter) Validate() error {
	if f.Limit < 0 {
		return &trip.ValidationError{Field: "limit", Reason: "must be non-negative"}
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return &trip.ValidationError{Field: "from", Reason: "must not be after to"}
	}
	return nil
}
