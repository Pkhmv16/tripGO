package outbox

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
)

func (r *Repository) PendingStats(ctx context.Context) (int64, float64, error) {
	query, args, err := squirrel.Select("count(*)", "COALESCE(EXTRACT(EPOCH FROM statement_timestamp() - min(created_at)), 0)::float8").From("outbox_events").
		Where(squirrel.Eq{"published_at": nil}).ToSql()
	if err != nil {
		return 0, 0, fmt.Errorf("build pending outbox count: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	var count int64
	var ageSeconds float64
	if err := transaction.Executor(ctx, r.pool).QueryRow(ctx, query, args...).Scan(&count, &ageSeconds); err != nil {
		return 0, 0, fmt.Errorf("count pending outbox events: %w", err)
	}
	return count, max(0, ageSeconds), nil
}
