package convert

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
)

func TestToProto(t *testing.T) {
	now := time.Now().UTC()
	tests := []struct {
		name  string
		input *trip.Trip
		code  codes.Code
		check func(*testing.T, *tripv1.Trip)
	}{
		{name: "nil", code: codes.Internal, check: func(*testing.T, *tripv1.Trip) {}},
		{name: "unknown status", input: &trip.Trip{Status: "unknown"}, code: codes.Internal, check: func(*testing.T, *tripv1.Trip) {}},
		{
			name: "zero times", input: &trip.Trip{Status: trip.StatusActive, FinishedAt: new(time.Time), LastPositionAt: new(time.Time)},
			check: func(t *testing.T, got *tripv1.Trip) {
				t.Helper()
				if got.StartedAt != nil || got.FinishedAt != nil || got.LastPositionAt != nil {
					t.Fatalf("expected absent timestamps: %v", got)
				}
			},
		},
		{
			name: "completed", input: &trip.Trip{Status: trip.StatusCompleted, StartedAt: now, FinishedAt: &now, LastPositionAt: &now},
			check: func(t *testing.T, got *tripv1.Trip) {
				t.Helper()
				if got.Status != tripv1.TripStatus_TRIP_STATUS_COMPLETED || !got.FinishedAt.AsTime().Equal(now) ||
					!got.LastPositionAt.AsTime().Equal(now) {
					t.Fatalf("unexpected completed trip: %v", got)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Trip(tt.input)
			if status.Code(err) != tt.code {
				t.Fatalf("error = %v, want %s", err, tt.code)
			}
			tt.check(t, got)
		})
	}
}
