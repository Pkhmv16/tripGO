package listpositions

import (
	"context"
	"errors"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

type Usecase struct {
	trips     tripRepository
	positions positionRepository
	logger    logger
}

func New(trips tripRepository, positions positionRepository, log logger) *Usecase {
	return &Usecase{trips: trips, positions: positions, logger: log}
}

func (uc *Usecase) ListPositions(ctx context.Context, id trip.TripId) ([]trip.Position, error) {
	return uc.ListPositionsFiltered(ctx, id, model.PositionFilter{})
}

func (uc *Usecase) ListPositionsFiltered(ctx context.Context, id trip.TripId, filter model.PositionFilter) ([]trip.Position, error) {
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	if _, err := uc.trips.Get(ctx, id); err != nil {
		if !errors.Is(err, trip.ErrTripNotFound) {
			uc.logger.ErrorContext(ctx, "trip lookup for route failed", "trip_id", id, "error", err)
		}
		return nil, err
	}
	positions, err := uc.positions.ListByTripFiltered(ctx, id, filter)
	if err != nil {
		uc.logger.ErrorContext(ctx, "trip positions retrieval failed", "trip_id", id, "error", err)
		return nil, err
	}
	return positions, nil
}
