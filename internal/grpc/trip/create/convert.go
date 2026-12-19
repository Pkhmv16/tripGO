package create

import (
	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func fromProto(request *tripv1.CreateTripRequest) (model.CreateTripParams, error) {
	if request == nil || request.StartPoint == nil || request.EndPoint == nil {
		return model.CreateTripParams{}, &trip.ValidationError{Field: "coordinates", Reason: "start_point and end_point are required"}
	}
	params := model.CreateTripParams{
		UserId: trip.UserId(request.UserId), DriverId: trip.DriverId(request.DriverId),
		StartLatitude: request.StartPoint.Latitude, StartLongitude: request.StartPoint.Longitude,
		EndLatitude: request.EndPoint.Latitude, EndLongitude: request.EndPoint.Longitude, Price: request.Price,
	}
	return params, params.Validate()
}
