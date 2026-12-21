//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

func IsOutboxIDConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "outbox_events_pkey"
}

func RequireSingleCompletion(t *testing.T, pool *pgxpool.Pool, id trip.TripId, finishedAt time.Time) {
	t.Helper()
	query, args, err := squirrel.Select("trip_id", "changed_at").From("trip_status_history").
		Where(squirrel.Eq{"from_status": trip.StatusActive, "to_status": trip.StatusCompleted}).
		PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	type transition struct {
		ID        trip.TripId
		ChangedAt time.Time
	}
	change, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[transition])
	if err != nil || change.ID != id || !change.ChangedAt.Equal(finishedAt) {
		t.Fatalf("expected one completion for trip %s at %v, got %+v, err=%v", id, finishedAt, change, err)
	}
}
