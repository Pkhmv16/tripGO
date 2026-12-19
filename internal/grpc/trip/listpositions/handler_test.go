package listpositions_test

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
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/listpositions"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func TestListPositions(t *testing.T) {
	const id = "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"
	from := time.Now().UTC()
	to := from.Add(time.Hour)
	request := &tripv1.ListPositionsRequest{TripId: id}
	filtered := &tripv1.ListPositionsRequest{TripId: id, From: timestamppb.New(from), To: timestamppb.New(to), Limit: 10}
	filter := model.PositionFilter{From: &from, To: &to, Limit: 10}
	point := trip.Position{ID: 1, TripID: id, Latitude: 59.9, Longitude: 30.3, RecordedAt: from}
	tests := []struct {
		name    string
		request *tripv1.ListPositionsRequest
		setup   func(*MockusecaseContract)
		code    codes.Code
		want    *tripv1.ListPositionsResponse
	}{
		{name: "filtered", request: filtered, want: &tripv1.ListPositionsResponse{Positions: []*tripv1.Position{convert.Position(point)}}, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().ListPositionsFiltered(gomock.Any(), trip.TripId(id), filter).Return([]trip.Position{point}, nil)
		}},
		{name: "empty", request: request, want: &tripv1.ListPositionsResponse{}, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().ListPositionsFiltered(gomock.Any(), trip.TripId(id), model.PositionFilter{}).Return(nil, nil)
		}},
		{name: "missing trip", request: request, code: codes.NotFound, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().ListPositionsFiltered(gomock.Any(), trip.TripId(id), model.PositionFilter{}).Return(nil, trip.ErrTripNotFound)
		}},
		{name: "internal", request: request, code: codes.Internal, setup: func(uc *MockusecaseContract) {
			uc.EXPECT().ListPositionsFiltered(gomock.Any(), trip.TripId(id), model.PositionFilter{}).Return(nil, errors.New("database failure"))
		}},
		{name: "nil request", code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "negative limit", request: &tripv1.ListPositionsRequest{TripId: id, Limit: -1}, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "reversed range", request: &tripv1.ListPositionsRequest{TripId: id, From: timestamppb.New(to), To: timestamppb.New(from)}, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
		{name: "invalid timestamp", request: &tripv1.ListPositionsRequest{TripId: id, To: &timestamppb.Timestamp{Nanos: -1}}, code: codes.InvalidArgument, setup: func(*MockusecaseContract) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecaseContract(gomock.NewController(t))
			tt.setup(uc)
			got, err := listpositions.New(uc).ListPositions(t.Context(), tt.request)
			if status.Code(err) != tt.code || !proto.Equal(got, tt.want) {
				t.Fatalf("ListPositions = %v, %v, want %v, %s", got, err, tt.want, tt.code)
			}
		})
	}
}
