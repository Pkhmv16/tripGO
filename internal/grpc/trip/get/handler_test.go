package get_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	grpctrip "github.com/Pkhmv16/tripGO/internal/grpc/trip"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/get"
)

const testTripID = "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"

func TestGetTripErrors(t *testing.T) {
	tests := []struct {
		name    string
		request *tripv1.GetTripRequest
		setup   func(*MockusecaseContract)
		code    codes.Code
		message string
	}{
		{name: "nil request", setup: func(*MockusecaseContract) {}, code: codes.InvalidArgument, message: "trip_id must be a UUID"},
		{
			name: "invalid ID", request: &tripv1.GetTripRequest{TripId: "invalid"}, setup: func(*MockusecaseContract) {},
			code: codes.InvalidArgument, message: "trip_id must be a UUID",
		},
		{name: "missing trip", request: &tripv1.GetTripRequest{TripId: testTripID}, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().GetTrip(gomock.Any(), testTripID).Return(nil, trip.ErrTripNotFound)
		}, code: codes.NotFound, message: "trip not found"},
		{name: "internal error", request: &tripv1.GetTripRequest{TripId: testTripID}, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().GetTrip(gomock.Any(), testTripID).Return(nil, errors.New("secret database details"))
		}, code: codes.Internal, message: "internal server error"},
		{name: "nil result", request: &tripv1.GetTripRequest{TripId: testTripID}, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().GetTrip(gomock.Any(), testTripID).Return(nil, nil)
		}, code: codes.Internal, message: "internal server error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecaseContract(gomock.NewController(t))
			tt.setup(uc)
			response, err := get.New(uc).GetTrip(t.Context(), tt.request)
			if response != nil || status.Code(err) != tt.code || status.Convert(err).Message() != tt.message {
				t.Fatalf("GetTrip = %v, %v, want nil, %s: %s", response, err, tt.code, tt.message)
			}
		})
	}
}

func TestGetTripOverGRPC(t *testing.T) {
	startedAt := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	current := trip.NewTrip(trip.TripId(testTripID), "user", "driver", 59.9, 30.3, 60, 31, 1450, startedAt)
	uc := NewMockusecaseContract(gomock.NewController(t))
	uc.EXPECT().GetTrip(gomock.Any(), testTripID).Return(current, nil)
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	tripv1.RegisterTripServiceServer(server, &grpctrip.Server{GetHandler: get.New(uc)})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		if err := <-done; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve gRPC: %v", err)
		}
	})
	client, err := grpc.NewClient("passthrough:///test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	response, err := tripv1.NewTripServiceClient(client).GetTrip(ctx, &tripv1.GetTripRequest{TripId: testTripID})
	if err != nil {
		t.Fatal(err)
	}
	if response.Id != testTripID || response.Price != current.Price || response.UserId != string(current.UserId) ||
		response.DriverId != string(current.DriverId) || response.Status != tripv1.TripStatus_TRIP_STATUS_ACTIVE ||
		!response.StartedAt.AsTime().Equal(startedAt) || response.FinishedAt != nil || response.LastPositionAt != nil ||
		response.StartPoint.Latitude != current.StartLatitude || response.EndPoint.Longitude != current.EndLongitude {
		t.Fatalf("unexpected trip: %v", response)
	}
}
