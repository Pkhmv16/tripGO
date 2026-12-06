package listpositions

import (
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func fromProto(request *tripv1.ListPositionsRequest) (model.PositionFilter, error) {
	if err := convert.TripID(request.GetTripId()); err != nil {
		return model.PositionFilter{}, err
	}
	from, err := convert.Time(request.From, "from")
	if err != nil {
		return model.PositionFilter{}, err
	}
	to, err := convert.Time(request.To, "to")
	if err != nil {
		return model.PositionFilter{}, err
	}
	filter := model.PositionFilter{From: from, To: to, Limit: request.Limit}
	return filter, filter.Validate()
}
