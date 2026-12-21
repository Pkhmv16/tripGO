//go:build integration

package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/model"
	repo "github.com/Pkhmv16/tripGO/internal/repository/postgres/outbox"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
	"github.com/Pkhmv16/tripGO/internal/worker/outbox"
)

func TestOutboxDelivery(t *testing.T) {
	pool := testpostgres.NewPool(t)
	const timeout = 10 * time.Second
	tx := transaction.NewTxManager(pool, timeout, timeout)
	store := repo.New(pool, timeout)
	newWorker := func(t *testing.T, pub *Mockpublisher) *outbox.Worker {
		t.Helper()
		w, err := outbox.New(tx, store, pub, func(int) time.Duration { return time.Hour }, 10, slog.New(slog.DiscardHandler), noop.NewMeterProvider().Meter("test"))
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	save := func(t *testing.T, tripID string) string {
		t.Helper()
		event := model.OutboxEvent{ID: uuid.NewString(), AggregateID: tripID, AggregateType: "trip", EventType: model.TripCompletedEventType, Payload: []byte("{}")}
		if err := tx.Do(t.Context(), func(ctx context.Context) error { return store.Save(ctx, event) }); err != nil {
			t.Fatal(err)
		}
		return event.ID
	}
	process := func(t *testing.T, w *outbox.Worker) {
		t.Helper()
		if err := w.ProcessBatch(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	checkPending := func(t *testing.T, want int64) {
		t.Helper()
		n, _, err := store.PendingStats(t.Context())
		if err != nil || n != want {
			t.Fatalf("pending = %d, want %d, error = %v", n, want, err)
		}
	}
	match := func(id string) gomock.Matcher {
		return gomock.Cond(func(e model.OutboxEvent) bool { return e.ID == id })
	}
	t.Run("retry after outage preserves trip order", func(t *testing.T) {
		tripID := uuid.NewString()
		first := save(t, tripID)
		second := save(t, tripID)
		pub := NewMockpublisher(gomock.NewController(t))
		w := newWorker(t, pub)
		pub.EXPECT().Publish(gomock.Any(), match(first)).Return(errors.New("broker down"))
		process(t, w)
		process(t, w)
		checkPending(t, 2)
		query, args, err := squirrel.Update("outbox_events").
			Set("next_attempt_at", squirrel.Expr("statement_timestamp()")).
			Where(squirrel.Eq{"id": first, "attempts": 1, "last_error": "broker down", "published_at": nil}).
			Where(squirrel.Expr("next_attempt_at > statement_timestamp()")).
			PlaceholderFormat(squirrel.Dollar).ToSql()
		if err != nil {
			t.Fatal(err)
		}
		tag, err := pool.Exec(t.Context(), query, args...)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("expected one delayed event: %v, %v", tag, err)
		}
		pub.EXPECT().Publish(gomock.Any(), match(first))
		process(t, w)
		checkPending(t, 1)
		pub.EXPECT().Publish(gomock.Any(), match(second))
		process(t, w)
		checkPending(t, 0)
	})
	t.Run("another replica skips in-flight event", func(t *testing.T) {
		id := save(t, uuid.NewString())
		ctrl := gomock.NewController(t)
		pub := NewMockpublisher(ctrl)
		first := newWorker(t, pub)
		second := newWorker(t, NewMockpublisher(ctrl))
		pub.EXPECT().Publish(gomock.Any(), match(id)).Do(func(context.Context, model.OutboxEvent) {
			process(t, second)
		})
		process(t, first)
		checkPending(t, 0)
		process(t, second)
	})
}
