//go:build integration

package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/outbox"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
)

func newEvent(t *testing.T, tripID string) model.OutboxEvent {
	t.Helper()
	event, err := model.NewTripCompletedOutboxEvent(model.TripCompletedEvent{
		EventID: uuid.NewString(), EventType: model.TripCompletedEventType, TripID: trip.TripId(tripID),
	})
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func TestOutboxRepository(t *testing.T) {
	pool := testpostgres.NewPool(t)
	const timeout = 3 * time.Second
	tx := transaction.NewTxManager(pool, timeout, timeout)
	repo := outbox.New(pool, timeout)
	first := newEvent(t, uuid.NewString())
	second := newEvent(t, first.AggregateID)
	other := newEvent(t, uuid.NewString())

	t.Run("rollback removes event", func(t *testing.T) {
		rollback := errors.New("rollback")
		err := tx.Do(t.Context(), func(ctx context.Context) error {
			if err := repo.Save(ctx, first); err != nil {
				return err
			}
			checkPending(t, ctx, repo, 1)
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		checkPending(t, t.Context(), repo, 0)
	})

	t.Run("locked and delayed events preserve trip order", func(t *testing.T) {
		ctx := t.Context()
		if err := tx.Do(ctx, func(txCtx context.Context) error {
			for _, event := range []model.OutboxEvent{first, second, other} {
				if err := repo.Save(txCtx, event); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		err := tx.Do(ctx, func(locked context.Context) error {
			batch := fetch(t, locked, repo, 1, first.ID)
			var payload model.TripCompletedEvent
			if err := json.Unmarshal(batch[0].Payload, &payload); err != nil {
				return err
			}
			if payload.EventID != first.ID || batch[0].Attempts != 0 || batch[0].LastError != nil {
				t.Fatalf("unexpected first event: %+v", batch[0])
			}
			if err := tx.Do(ctx, func(replica context.Context) error {
				fetch(t, replica, repo, 10, other.ID)
				return repo.MarkPublished(replica, other.ID)
			}); err != nil {
				return err
			}
			return repo.MarkFailed(locked, first.ID, "broker unavailable", time.Hour)
		})
		if err != nil {
			t.Fatal(err)
		}
		checkPending(t, ctx, repo, 2)
		if err := tx.Do(ctx, func(txCtx context.Context) error {
			fetch(t, txCtx, repo, 10)
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		query, args, err := squirrel.Update("outbox_events").
			Set("next_attempt_at", squirrel.Expr("now()")).
			Where(squirrel.Eq{"id": first.ID}).PlaceholderFormat(squirrel.Dollar).ToSql()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
		err = tx.Do(ctx, func(txCtx context.Context) error {
			event := fetch(t, txCtx, repo, 10, first.ID)[0]
			if event.Attempts != 1 || event.LastError == nil || *event.LastError != "broker unavailable" {
				t.Fatalf("unexpected retry state: %+v", event)
			}
			if err := repo.MarkPublished(txCtx, first.ID); err != nil {
				return err
			}
			fetch(t, txCtx, repo, 10, second.ID)
			return repo.MarkPublished(txCtx, second.ID)
		})
		if err != nil {
			t.Fatal(err)
		}
		checkPending(t, ctx, repo, 0)
	})
}

func checkPending(t *testing.T, ctx context.Context, repo *outbox.Repository, want int64) {
	t.Helper()
	if count, _, err := repo.PendingStats(ctx); err != nil || count != want {
		t.Fatalf("pending = %d, want %d, err = %v", count, want, err)
	}
}

func fetch(t *testing.T, ctx context.Context, repo *outbox.Repository, limit int, ids ...string) []model.OutboxEvent {
	t.Helper()
	batch, err := repo.FetchPending(ctx, limit)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != len(ids) {
		t.Fatalf("received %d events, want %d", len(batch), len(ids))
	}
	for i, id := range ids {
		if batch[i].ID != id {
			t.Fatalf("batch[%d] = %s, want %s", i, batch[i].ID, id)
		}
	}
	return batch
}
