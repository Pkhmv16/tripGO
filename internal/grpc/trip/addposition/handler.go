package addposition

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

func (h *Handler) AddPosition(ctx context.Context, request *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	position, err := fromProto(request)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	saved, err := h.usecase.SavePosition(ctx, position)
	if err != nil {
		return nil, domainerror.From(ctx, err)
	}
	return convert.Position(saved), nil
}
