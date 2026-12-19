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
	active := t.Context()
	canceled, cancel := context.WithCancel(active)
	cancel()
	expired, stop := context.WithTimeout(active, 0)
	defer stop()

	tests := []struct {
		name string
		ctx  context.Context
		err  error
		code codes.Code
	}{
		{name: "success", ctx: active, code: codes.OK},
		{name: "validation", ctx: active, err: &trip.ValidationError{Field: "price", Reason: "must be nonnegative"}, code: codes.InvalidArgument},
		{name: "missing", ctx: active, err: fmt.Errorf("wrapped: %w", trip.ErrTripNotFound), code: codes.NotFound},
		{name: "completed", ctx: active, err: trip.ErrTripAlreadyCompleted, code: codes.FailedPrecondition},
		{name: "busy", ctx: active, err: trip.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "request canceled", ctx: canceled, err: fmt.Errorf("query: %w", canceled.Err()), code: codes.Canceled},
		{name: "request deadline", ctx: expired, err: fmt.Errorf("query: %w", expired.Err()), code: codes.DeadlineExceeded},
		{name: "internal cancellation", ctx: active, err: fmt.Errorf("query: %w", canceled.Err()), code: codes.Internal},
		{name: "internal timeout", ctx: active, err: fmt.Errorf("query: %w", expired.Err()), code: codes.Internal},
		{name: "unknown", ctx: active, err: errors.New("database details"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := status.Code(domainerror.From(tt.ctx, tt.err)); got != tt.code {
				t.Fatalf("code = %s, want %s", got, tt.code)
			}
		})
	}
}
