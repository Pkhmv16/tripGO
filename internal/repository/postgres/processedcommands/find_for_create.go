package processedcommands

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
)

func (r *Repository) FindForCreate(ctx context.Context, commandID string) (*trip.TripId, error) {
	_, ok := transaction.TxFromContext(ctx)
	if !ok {
		return nil, errors.New("processed command lookup requires a transaction")
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	tx := transaction.Executor(ctx, r.pool)
	query, args, err := squirrel.Select().
		Column("pg_advisory_xact_lock(hashtextextended('trip-command:' || ?::uuid::text, 0))", commandID).
		PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		return nil, fmt.Errorf("build command lock: %w", err)
	}
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return nil, fmt.Errorf("lock command: %w", err)
	}
	query, args, err = squirrel.Select("trip_id").From("processed_commands").
		Where(squirrel.Eq{"command_id": commandID}).PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		return nil, fmt.Errorf("build command lookup: %w", err)
	}
	var id trip.TripId
	if err := tx.QueryRow(ctx, query, args...).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("find processed command: %w", err)
	}
	return &id, nil
}
