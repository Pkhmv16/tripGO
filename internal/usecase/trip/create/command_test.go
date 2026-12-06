package create_test

import (
	"context"
	"errors"
	"testing"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/usecase/trip/create"
)

func TestCreateTripFromCommand(t *testing.T) {
	const commandID = "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73"
	params := createParams()
	params.UserId = "5cb72c04-7650-45c9-a79b-bcdba0631e0c"
	params.DriverId = "8860b315-ec86-42eb-a17c-7c163d721ff5"
	dependencyErr := errors.New("command storage unavailable")
	setupInsert := func(f *fixture, commands *MockprocessedCommandRepository) {
		gomock.InOrder(
			commands.EXPECT().FindForCreate(f.txCtx, commandID).Return(nil, nil),
			f.ids.EXPECT().Generate().Return(testTripID), f.insertTrip(nil), f.saveHistory(nil),
		)
	}
	tests := []struct {
		name        string
		id          string
		params      model.CreateTripParams
		setup       func(*fixture, *MockprocessedCommandRepository)
		wantErr     error
		wantID      trip.TripId
		wantCreated bool
	}{
		{
			name: "new command", id: commandID, params: params, wantID: testTripID, wantCreated: true,
			setup: func(f *fixture, commands *MockprocessedCommandRepository) {
				f.transaction(nil, nil)
				setupInsert(f, commands)
				commands.EXPECT().Save(f.txCtx, commandID, trip.TripId(testTripID)).Return(nil)
				f.logSuccess()
			},
		},
		{
			name: "duplicate", id: commandID, params: params, wantID: "existing-trip",
			setup: func(f *fixture, commands *MockprocessedCommandRepository) {
				f.transaction(nil, nil)
				id := trip.TripId("existing-trip")
				gomock.InOrder(
					commands.EXPECT().FindForCreate(f.txCtx, commandID).Return(&id, nil),
					f.repo.EXPECT().Get(f.txCtx, id).Return(&trip.Trip{Id: id}, nil),
				)
			},
		},
		{
			name: "busy driver", id: commandID, params: params, wantErr: trip.ErrDriverBusy,
			setup: func(f *fixture, commands *MockprocessedCommandRepository) {
				f.transaction(trip.ErrDriverBusy, trip.ErrDriverBusy)
				gomock.InOrder(
					commands.EXPECT().FindForCreate(f.txCtx, commandID).Return(nil, nil),
					f.ids.EXPECT().Generate().Return(testTripID), f.insertTrip(trip.ErrDriverBusy),
				)
			},
		},
		{
			name: "command insert fails", id: commandID, params: params, wantErr: dependencyErr,
			setup: func(f *fixture, commands *MockprocessedCommandRepository) {
				f.transaction(dependencyErr, dependencyErr)
				setupInsert(f, commands)
				commands.EXPECT().Save(f.txCtx, commandID, trip.TripId(testTripID)).Return(dependencyErr)
				f.log.EXPECT().ErrorContext(gomock.Any(), "command trip creation failed", "command_id", commandID, "error", dependencyErr)
			},
		},
		{
			name: "commit fails", id: commandID, params: params, wantErr: dependencyErr,
			setup: func(f *fixture, commands *MockprocessedCommandRepository) {
				f.transaction(nil, dependencyErr)
				setupInsert(f, commands)
				commands.EXPECT().Save(f.txCtx, commandID, trip.TripId(testTripID)).Return(nil)
				f.log.EXPECT().ErrorContext(gomock.Any(), "command trip creation failed", "command_id", commandID, "error", dependencyErr)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			ctx := t.Context()
			f := &fixture{
				t: t, repo: NewMocktripRepository(ctrl), history: NewMocktripStatusChangeRepository(ctrl),
				keys: NewMockidempotencyRepository(ctrl), tx: NewMocktxManager(ctrl), ids: NewMockidGenerator(ctrl), log: NewMocklogger(ctrl),
				txCtx: context.WithValue(ctx, transactionContextKey{}, "transaction"), params: tt.params,
			}
			commands := NewMockprocessedCommandRepository(ctrl)
			tt.setup(f, commands)
			uc := create.New(f.repo, f.history, f.keys, commands, f.tx, f.ids, f.log,
				noop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{})
			got, created, err := uc.CreateTripFromCommand(ctx, tt.id, tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			var gotID trip.TripId
			if got != nil {
				gotID = got.Id
			}
			if gotID != tt.wantID || created != tt.wantCreated {
				t.Fatalf("result = %s, created=%v, want %s, %v", gotID, created, tt.wantID, tt.wantCreated)
			}
		})
	}
}

func TestCreateTripFromCommandValidatesInput(t *testing.T) {
	params := createParams()
	params.UserId = "5cb72c04-7650-45c9-a79b-bcdba0631e0c"
	params.DriverId = "8860b315-ec86-42eb-a17c-7c163d721ff5"
	invalidPrice := params
	invalidPrice.Price = -1
	tests := []struct {
		name      string
		commandID string
		params    model.CreateTripParams
		field     string
	}{
		{name: "invalid ID", commandID: "invalid", params: params, field: "command_id"},
		{name: "nil UUID", commandID: "00000000-0000-0000-0000-000000000000", params: params, field: "command_id"},
		{name: "negative price", commandID: testKey, params: invalidPrice, field: "price"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			uc := create.New(NewMocktripRepository(ctrl), NewMocktripStatusChangeRepository(ctrl),
				NewMockidempotencyRepository(ctrl), NewMockprocessedCommandRepository(ctrl),
				NewMocktxManager(ctrl), NewMockidGenerator(ctrl), NewMocklogger(ctrl),
				noop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{})
			_, _, err := uc.CreateTripFromCommand(t.Context(), tt.commandID, tt.params)
			var validationErr *trip.ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != tt.field {
				t.Fatalf("error = %v, want validation error for %s", err, tt.field)
			}
		})
	}
}
