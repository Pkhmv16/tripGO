package convert

import (
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
)

func Trip(current *trip.Trip) (*tripv1.Trip, error) {
	if current == nil {
		return nil, status.Error(codes.Internal, "internal server error")
	}
	var tripStatus tripv1.TripStatus
	switch current.Status {
	case trip.StatusActive:
		tripStatus = tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		tripStatus = tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return nil, status.Error(codes.Internal, "internal server error")
	}
	return &tripv1.Trip{
		Id: string(current.Id), UserId: string(current.UserId), DriverId: string(current.DriverId),
		StartPoint: &tripv1.Coordinates{Latitude: current.StartLatitude, Longitude: current.StartLongitude},
		EndPoint:   &tripv1.Coordinates{Latitude: current.EndLatitude, Longitude: current.EndLongitude},
		Price:      current.Price, Status: tripStatus, StartedAt: timestamp(current.StartedAt),
		FinishedAt: optionalTimestamp(current.FinishedAt), LastPositionAt: optionalTimestamp(current.LastPositionAt),
	}, nil
}

func Position(current trip.Position) *tripv1.Position {
	return &tripv1.Position{
		Id: current.ID, TripId: string(current.TripID),
		Coordinates: &tripv1.Coordinates{Latitude: current.Latitude, Longitude: current.Longitude},
		RecordedAt:  timestamp(current.RecordedAt),
	}
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}

func optionalTimestamp(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamp(*value)
}
