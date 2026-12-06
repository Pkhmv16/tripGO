package finish_test

import (
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/finish"
)

func TestFinishTrip(t *testing.T) {
	const id = "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"
	now := time.Now().UTC()
	current := trip.NewTrip(id, "user", "driver", 0, 0, 1, 1, 100, now.Add(-time.Hour))
	if err := current.Finish(now); err != nil {
		t.Fatal(err)
	}
	want, err := convert.Trip(current)
	if err != nil {
		t.Fatal(err)
	}
	request := &tripv1.FinishTripRequest{TripId: id}
	tests := []struct {
		name    string
		request *tripv1.FinishTripRequest
		setup   func(*MockusecaseContract)
		code    codes.Code
		want    *tripv1.Trip
	}{
		{name: "success", request: request, want: want, setup: func(uc *MockusecaseContract) { uc.EXPECT().FinishTrip(gomock.Any(), id).Return(current, nil) }},
		{name: "missing", request: request, code: codes.NotFound, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().FinishTrip(gomock.Any(), id).Return(nil, trip.ErrTripNotFound)
		}},
		{name: "completed", request: request, code: codes.FailedPrecondition, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().FinishTrip(gomock.Any(), id).Return(nil, trip.ErrTripAlreadyCompleted)
		}},
		{name: "internal", request: request, code: codes.Internal, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().FinishTrip(gomock.Any(), id).Return(nil, errors.New("database failure"))
		}},
		{name: "invalid ID", request: &tripv1.FinishTripRequest{TripId: "invalid"}, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "nil request", code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecaseContract(gomock.NewController(t))
			tt.setup(uc)
			got, err := finish.New(uc).FinishTrip(t.Context(), tt.request)
			if status.Code(err) != tt.code || !proto.Equal(got, tt.want) {
				t.Fatalf("FinishTrip = %v, %v, want %v, %s", got, err, tt.want, tt.code)
			}
		})
	}
}
