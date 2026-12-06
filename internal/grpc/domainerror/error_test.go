package domainerror_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/grpc/domainerror"
)

func TestFrom(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "success", code: codes.OK},
		{name: "validation", err: &trip.ValidationError{Field: "price", Reason: "must be nonnegative"}, code: codes.InvalidArgument},
		{name: "missing", err: fmt.Errorf("wrapped: %w", trip.ErrTripNotFound), code: codes.NotFound},
		{name: "completed", err: trip.ErrTripAlreadyCompleted, code: codes.FailedPrecondition},
		{name: "busy", err: trip.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "cancelled", err: context.Canceled, code: codes.Canceled},
		{name: "deadline", err: context.DeadlineExceeded, code: codes.DeadlineExceeded},
		{name: "unknown", err: errors.New("database details"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := status.Code(domainerror.From(tt.err)); got != tt.code {
				t.Fatalf("code = %s, want %s", got, tt.code)
			}
		})
	}
}
