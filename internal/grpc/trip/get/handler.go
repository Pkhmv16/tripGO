package get

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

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

func (h *Handler) GetTrip(ctx context.Context, request *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	if _, err := uuid.Parse(request.GetTripId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "trip_id must be a UUID")
	}
	current, err := h.usecase.GetTrip(ctx, request.GetTripId())
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	return convert.Trip(current)
}
