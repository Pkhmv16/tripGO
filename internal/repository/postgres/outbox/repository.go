package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
)

type Repository struct {
	pool         *pgxpool.Pool
	queryTimeout time.Duration
}

func New(pool *pgxpool.Pool, queryTimeout time.Duration) *Repository {
	return &Repository{pool: pool, queryTimeout: queryTimeout}
}

func pendingUpdate(id string) squirrel.UpdateBuilder {
	return squirrel.Update("outbox_events").
		Where(squirrel.Eq{"id": id, "published_at": nil}).
		PlaceholderFormat(squirrel.Dollar)
}

func (r *Repository) execOne(ctx context.Context, statement squirrel.Sqlizer) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return errors.New("outbox write requires a transaction")
	}
	query, args, err := statement.ToSql()
	if err != nil {
		return fmt.Errorf("build outbox query: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("expected one outbox row, affected %d", tag.RowsAffected())
	}
	return nil
}
