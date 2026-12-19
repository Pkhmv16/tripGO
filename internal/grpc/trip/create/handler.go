package create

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

func (h *Handler) CreateTrip(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	params, err := fromProto(request)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	current, _, err := h.usecase.CreateTrip(ctx, params)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	return convert.Trip(current)
}
