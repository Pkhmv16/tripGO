package finish

import (
	"context"

	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
	"github.com/Pkhmv16/tripGO/internal/grpc/domainerror"
)

type Handler struct {
	usecase usecaseContract
}

func New(uc usecaseContract) *Handler {
	return &Handler{usecase: uc}
}

func (h *Handler) FinishTrip(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	if err := convert.TripID(request.GetTripId()); err != nil {
		return nil, domainerror.From(ctx, err)
	}
	current, err := h.usecase.FinishTrip(ctx, request.GetTripId())
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	return convert.Trip(current)
}
