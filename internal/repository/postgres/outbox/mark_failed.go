package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
)

func (r *Repository) MarkFailed(ctx context.Context, id, lastError string, delay time.Duration) error {
	if delay < 0 {
		return errors.New("outbox retry delay must be nonnegative")
	}
	query := pendingUpdate(id).
		Set("attempts", squirrel.Expr("attempts + 1")).
		Set("last_error", lastError).
		Set("next_attempt_at", squirrel.Expr("statement_timestamp() + make_interval(secs => ?)", delay.Seconds()))
	if err := r.execOne(ctx, query); err != nil {
		return fmt.Errorf("mark outbox event failed: %w", err)
	}
	return nil
}
