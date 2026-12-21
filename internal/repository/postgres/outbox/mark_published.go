package outbox

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"
)

func (r *Repository) MarkPublished(ctx context.Context, id string) error {
	query := pendingUpdate(id).
		Set("published_at", squirrel.Expr("statement_timestamp()")).
		Set("last_error", nil)
	if err := r.execOne(ctx, query); err != nil {
		return fmt.Errorf("mark outbox event published: %w", err)
	}
	return nil
}
