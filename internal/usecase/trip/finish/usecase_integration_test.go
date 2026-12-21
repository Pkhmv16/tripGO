//go:build integration

package finish_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/outbox"
	triprepo "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripstatushistory"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
	"github.com/Pkhmv16/tripGO/internal/usecase/trip/finish"
)

func TestFinishTripOutboxAtomicity(t *testing.T) {
	pool := testpostgres.NewPool(t)
	const timeout = 5 * time.Second
	trips := triprepo.NewPgTripRepository(pool, timeout)
	history := tripstatushistory.NewPgTripStatusChangeRepository(pool, timeout)
	events := outbox.New(pool, timeout)
	tx := transaction.NewTxManager(pool, timeout, timeout)
	ids := NewMockidGenerator(gomock.NewController(t))
	ids.EXPECT().Generate().Return(testEventID).Times(2)
	uc := finish.New(trips, history, tx, events, ids, slog.New(slog.DiscardHandler),
		tracenoop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{})
	ctx := t.Context()
	first := createActiveTrip(t, trips)
	second := createActiveTrip(t, trips)

	finished, err := uc.FinishTrip(ctx, string(first.Id))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.FinishTrip(ctx, string(first.Id)); !errors.Is(err, trip.ErrTripAlreadyCompleted) {
		t.Fatalf("repeated finish error = %v", err)
	}
	got, err := uc.FinishTrip(ctx, string(second.Id))
	if got != nil || !testpostgres.IsOutboxIDConflict(err) {
		t.Fatalf("expected outbox ID conflict, got trip=%v error=%v", got, err)
	}

	saved, err := trips.Get(ctx, first.Id)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != trip.StatusCompleted || saved.FinishedAt == nil || !saved.FinishedAt.Equal(*finished.FinishedAt) {
		t.Fatalf("unexpected completed trip: %+v", saved)
	}
	unchanged, err := trips.Get(ctx, second.Id)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != trip.StatusActive || unchanged.FinishedAt != nil || !unchanged.UpdatedAt.Equal(second.UpdatedAt) {
		t.Fatalf("trip update survived rollback: %+v", unchanged)
	}

	testpostgres.RequireSingleCompletion(t, pool, first.Id, *saved.FinishedAt)

	err = tx.Do(ctx, func(txCtx context.Context) error {
		batch, err := events.FetchPending(txCtx, 10)
		if err != nil {
			return err
		}
		if len(batch) != 1 || batch[0].ID != testEventID || batch[0].AggregateID != string(first.Id) {
			t.Fatalf("unexpected pending events: %+v", batch)
		}
		var event model.TripCompletedEvent
		if err := json.Unmarshal(batch[0].Payload, &event); err != nil {
			return err
		}
		if event.EventID != testEventID || event.TripID != saved.Id || !event.FinishedAt.Equal(*saved.FinishedAt) {
			t.Fatalf("event does not match committed trip: %+v", event)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func createActiveTrip(t *testing.T, trips *triprepo.PgTripRepository) *trip.Trip {
	t.Helper()
	current := trip.NewTrip(trip.TripId(uuid.NewString()), trip.UserId(uuid.NewString()), trip.DriverId(uuid.NewString()),
		59, 30, 60, 31, 1450, time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond))
	if err := trips.Create(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	return current
}
