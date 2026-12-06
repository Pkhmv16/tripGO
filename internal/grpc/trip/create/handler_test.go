package create_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/convert"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/create"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func TestCreateTrip(t *testing.T) {
	const userID = "5cb72c04-7650-45c9-a79b-bcdba0631e0c"
	const driverID = "8860b315-ec86-42eb-a17c-7c163d721ff5"
	request := &tripv1.CreateTripRequest{UserId: userID, DriverId: driverID, StartPoint: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3}, EndPoint: &tripv1.Coordinates{Latitude: 60, Longitude: 31}, Price: 1450}
	params := model.CreateTripParams{UserId: userID, DriverId: driverID, StartLatitude: 59.9, StartLongitude: 30.3, EndLatitude: 60, EndLongitude: 31, Price: 1450}
	current := trip.NewTrip("trip", userID, driverID, 59.9, 30.3, 60, 31, 1450, time.Now().UTC())
	want, err := convert.Trip(current)
	if err != nil {
		t.Fatal(err)
	}
	negativePrice := proto.Clone(request).(*tripv1.CreateTripRequest)
	negativePrice.Price = -1
	badCoordinate := proto.Clone(request).(*tripv1.CreateTripRequest)
	badCoordinate.StartPoint.Latitude = math.NaN()
	badID := proto.Clone(request).(*tripv1.CreateTripRequest)
	badID.UserId = "invalid"
	missingPoint := proto.Clone(request).(*tripv1.CreateTripRequest)
	missingPoint.EndPoint = nil
	tests := []struct {
		name    string
		request *tripv1.CreateTripRequest
		setup   func(*MockusecaseContract)
		code    codes.Code
		want    *tripv1.Trip
	}{
		{name: "success", request: request, want: want, setup: func(uc *MockusecaseContract) { uc.EXPECT().CreateTrip(gomock.Any(), params).Return(current, true, nil) }},
		{name: "driver busy", request: request, code: codes.AlreadyExists, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().CreateTrip(gomock.Any(), params).Return(nil, false, trip.ErrDriverBusy)
		}},
		{name: "validation", request: request, code: codes.InvalidArgument, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().CreateTrip(gomock.Any(), params).Return(nil, false, &trip.ValidationError{Field: "price", Reason: "invalid"})
		}},
		{name: "internal", request: request, code: codes.Internal, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().CreateTrip(gomock.Any(), params).Return(nil, false, errors.New("database failure"))
		}},
		{name: "nil request", code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "missing point", request: missingPoint, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "negative price", request: negativePrice, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "NaN coordinate", request: badCoordinate, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "invalid UUID", request: badID, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecaseContract(gomock.NewController(t))
			tt.setup(uc)
			got, err := create.New(uc).CreateTrip(t.Context(), tt.request)
			if status.Code(err) != tt.code || !proto.Equal(got, tt.want) {
				t.Fatalf("CreateTrip = %v, %v, want %v, %s", got, err, tt.want, tt.code)
			}
		})
	}
}
