//go:build integration

package create_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	tripuuid "github.com/Pkhmv16/tripGO/internal/infra/uuid"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/processedcommands"
	triprepository "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	tripidempotency "github.com/Pkhmv16/tripGO/internal/repository/postgres/tripidempotency"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripstatushistory"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
	"github.com/Pkhmv16/tripGO/internal/usecase/trip/create"
)

type fixedID string

func (id fixedID) Generate() string {
	return string(id)
}

func TestCreateTripFromCommandIntegration(t *testing.T) {
	pool := testpostgres.NewPool(t)
	const timeout = 5 * time.Second
	trips := triprepository.NewPgTripRepository(pool, timeout)
	history := tripstatushistory.NewPgTripStatusChangeRepository(pool, timeout)
	keys := tripidempotency.NewPgIdempotencyRepository(pool, timeout, time.Hour)
	commands := processedcommands.New(pool, timeout)
	tx := transaction.NewTxManager(pool, timeout, timeout)
	logger := slog.New(slog.DiscardHandler)
	tracer := tracenoop.NewTracerProvider().Tracer("test")
	uc := create.New(trips, history, keys, commands, tx, tripuuid.Generator{}, logger, tracer, metricnoop.Int64Counter{})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	params := model.CreateTripParams{UserId: trip.UserId(uuid.NewString()), DriverId: trip.DriverId(uuid.NewString()), Price: 100}
	commandID := uuid.NewString()

	original, created, err := uc.CreateTripFromCommand(ctx, commandID, params)
	if err != nil || !created {
		t.Fatalf("first delivery = %v, created=%v, error=%v", original, created, err)
	}
	replayed, created, err := uc.CreateTripFromCommand(ctx, commandID, params)
	if err != nil || created || replayed.Id != original.Id {
		t.Fatalf("duplicate = %v, created=%v, error=%v", replayed, created, err)
	}
	busyCommandID := uuid.NewString()
	if _, _, err := uc.CreateTripFromCommand(ctx, busyCommandID, params); !errors.Is(err, trip.ErrDriverBusy) {
		t.Fatalf("new command for busy driver = %v, want driver busy", err)
	}
	if err := tx.Do(ctx, func(ctx context.Context) error {
		id, err := commands.FindForCreate(ctx, busyCommandID)
		if err == nil && id != nil {
			t.Error("failed command was marked as processed")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	type result struct {
		current *trip.Trip
		created bool
		err     error
	}
	parallelCommand := uuid.NewString()
	parallelParams := params
	parallelParams.DriverId = trip.DriverId(uuid.NewString())
	start := make(chan struct{})
	results := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			current, created, err := uc.CreateTripFromCommand(ctx, parallelCommand, parallelParams)
			results <- result{current: current, created: created, err: err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.current.Id != second.current.Id || first.created == second.created {
		t.Fatalf("concurrent delivery = %+v, %+v", first, second)
	}

	blockedCommand := uuid.NewString()
	rolledBackID := uuid.NewString()
	if _, err := pool.Exec(ctx, "ALTER TABLE processed_commands ADD CONSTRAINT reject_command CHECK (command_id <> '"+blockedCommand+"'::uuid) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	rollbackParams := params
	rollbackParams.DriverId = trip.DriverId(uuid.NewString())
	rollbackUC := create.New(trips, history, keys, commands, tx, fixedID(rolledBackID), logger, tracer, metricnoop.Int64Counter{})
	if _, _, err := rollbackUC.CreateTripFromCommand(ctx, blockedCommand, rollbackParams); err == nil {
		t.Fatal("expected command insert failure")
	}
	if _, err := trips.Get(ctx, trip.TripId(rolledBackID)); !errors.Is(err, trip.ErrTripNotFound) {
		t.Fatalf("trip after rollback = %v, want not found", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE processed_commands DROP CONSTRAINT reject_command"); err != nil {
		t.Fatal(err)
	}
	retried, created, err := rollbackUC.CreateTripFromCommand(ctx, blockedCommand, rollbackParams)
	if err != nil || !created || string(retried.Id) != rolledBackID {
		t.Fatalf("retry after rollback = %v, created=%v, error=%v", retried, created, err)
	}
}
