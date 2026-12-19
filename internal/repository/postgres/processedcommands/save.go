package processedcommands

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
)

func (r *Repository) Save(ctx context.Context, commandID string, tripID trip.TripId) error {
	_, ok := transaction.TxFromContext(ctx)
	if !ok {
		return errors.New("processed command insert requires a transaction")
	}
	query, args, err := squirrel.Insert("processed_commands").Columns("command_id", "trip_id").
		Values(commandID, tripID).PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		return fmt.Errorf("build processed command insert: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	tx := transaction.Executor(ctx, r.pool)
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("insert processed command: %w", err)
	}
	return nil
}
