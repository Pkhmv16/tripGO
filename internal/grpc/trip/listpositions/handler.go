package listpositions

import (
	"context"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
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

func (h *Handler) ListPositions(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	filter, err := fromProto(request)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	points, err := h.usecase.ListPositionsFiltered(ctx, trip.TripId(request.TripId), filter)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	response := &tripv1.ListPositionsResponse{Positions: make([]*tripv1.Position, 0, len(points))}
	for _, point := range points {
		response.Positions = append(response.Positions, convert.Position(point))
	}
	return response, nil
}
