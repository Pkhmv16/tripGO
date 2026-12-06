package addposition_test

import (
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/addposition"
)

func TestAddPosition(t *testing.T) {
	const id = "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"
	now := time.Now().UTC()
	input := trip.Position{TripID: id, Latitude: 59.9, Longitude: 30.3, RecordedAt: now}
	saved := input
	saved.ID = 42
	request := &tripv1.AddPositionRequest{TripId: id, Coordinates: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3}, RecordedAt: timestamppb.New(now)}
	missingCoordinates := proto.Clone(request).(*tripv1.AddPositionRequest)
	missingCoordinates.Coordinates = nil
	missingTime := proto.Clone(request).(*tripv1.AddPositionRequest)
	missingTime.RecordedAt = nil
	invalidTime := proto.Clone(request).(*tripv1.AddPositionRequest)
	invalidTime.RecordedAt = &timestamppb.Timestamp{Nanos: -1}
	tests := []struct {
		name    string
		request *tripv1.AddPositionRequest
		setup   func(*MockusecaseContract)
		code    codes.Code
		want    *tripv1.Position
	}{
		{name: "success", request: request, want: convert.Position(saved), setup: func(uc *MockusecaseContract) { uc.EXPECT().SavePosition(gomock.Any(), input).Return(saved, nil) }},
		{name: "missing trip", request: request, code: codes.NotFound, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().SavePosition(gomock.Any(), input).Return(trip.Position{}, trip.ErrTripNotFound)
		}},
		{name: "completed", request: request, code: codes.FailedPrecondition, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().SavePosition(gomock.Any(), input).Return(trip.Position{}, trip.ErrTripAlreadyCompleted)
		}},
		{name: "validation", request: request, code: codes.InvalidArgument, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().SavePosition(gomock.Any(), input).Return(trip.Position{}, &trip.ValidationError{Field: "recorded_at", Reason: "invalid"})
		}},
		{name: "internal", request: request, code: codes.Internal, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().SavePosition(gomock.Any(), input).Return(trip.Position{}, errors.New("database failure"))
		}},
		{name: "nil request", code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "missing coordinates", request: missingCoordinates, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "missing time", request: missingTime, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "invalid timestamp", request: invalidTime, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecaseContract(gomock.NewController(t))
			tt.setup(uc)
			got, err := addposition.New(uc).AddPosition(t.Context(), tt.request)
			if status.Code(err) != tt.code || !proto.Equal(got, tt.want) {
				t.Fatalf("AddPosition = %v, %v, want %v, %s", got, err, tt.want, tt.code)
			}
		})
	}
}
