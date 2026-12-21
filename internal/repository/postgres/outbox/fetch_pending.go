package outbox

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func (r *Repository) FetchPending(ctx context.Context, limit int) ([]model.OutboxEvent, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return nil, errors.New("outbox fetch requires a transaction")
	}
	if limit <= 0 {
		return nil, errors.New("outbox batch size must be positive")
	}

	earlier := squirrel.Select("1").From("outbox_events AS prev").
		Where(squirrel.Eq{"prev.published_at": nil}).
		Where(squirrel.Expr("prev.aggregate_type = e.aggregate_type")).
		Where(squirrel.Expr("prev.aggregate_id = e.aggregate_id")).
		Where(squirrel.Expr("(prev.created_at, prev.id) < (e.created_at, e.id)"))
	query, args, err := squirrel.Select(
		"e.id", "e.aggregate_type", "e.aggregate_id", "e.event_type", "e.payload",
		"e.created_at", "e.attempts", "e.next_attempt_at", "e.last_error",
	).From("outbox_events AS e").
		Where(squirrel.Eq{"e.published_at": nil}).
		Where(squirrel.Expr("e.next_attempt_at <= statement_timestamp()")).
		Where(squirrel.Expr("NOT EXISTS (?)", earlier)).
		OrderBy("e.next_attempt_at", "e.created_at", "e.id").
		Limit(uint64(limit)).
		Suffix("FOR UPDATE OF e SKIP LOCKED").
		PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		return nil, fmt.Errorf("build pending outbox query: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query pending outbox events: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.OutboxEvent, error) {
		var event model.OutboxEvent
		err := row.Scan(&event.ID, &event.AggregateType, &event.AggregateID, &event.EventType, &event.Payload,
			&event.CreatedAt, &event.Attempts, &event.NextAttemptAt, &event.LastError)
		return event, err
	})
	if err != nil {
		return nil, fmt.Errorf("read pending outbox events: %w", err)
	}
	return events, nil
}
