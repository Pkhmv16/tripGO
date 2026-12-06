package addposition

import (
	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
)

func fromProto(request *tripv1.AddPositionRequest) (trip.Position, error) {
	if err := convert.TripID(request.GetTripId()); err != nil {
		return trip.Position{}, err
	}
	if request.Coordinates == nil || request.RecordedAt == nil {
		return trip.Position{}, &trip.ValidationError{Field: "position", Reason: "coordinates and recorded_at are required"}
	}
	recordedAt, err := convert.Time(request.RecordedAt, "recorded_at")
	if err != nil {
		return trip.Position{}, err
	}
	return trip.Position{
		TripID: trip.TripId(request.TripId), Latitude: request.Coordinates.Latitude,
		Longitude: request.Coordinates.Longitude, RecordedAt: *recordedAt,
	}, nil
}
