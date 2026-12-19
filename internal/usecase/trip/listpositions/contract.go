//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package listpositions_test
package listpositions

import (
	"context"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

type tripRepository interface {
	Get(context.Context, trip.TripId) (*trip.Trip, error)
}

type positionRepository interface {
	ListByTripFiltered(context.Context, trip.TripId, model.PositionFilter) ([]trip.Position, error)
}

type logger interface {
	ErrorContext(context.Context, string, ...any)
}
