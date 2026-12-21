package outbox

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/Pkhmv16/tripGO/internal/model"
)

func (r *Repository) Save(ctx context.Context, event model.OutboxEvent) error {
	query := squirrel.Insert("outbox_events").
		Columns("id", "aggregate_type", "aggregate_id", "event_type", "payload", "created_at").
		Values(event.ID, event.AggregateType, event.AggregateID, event.EventType, event.Payload, squirrel.Expr("clock_timestamp()")).
		PlaceholderFormat(squirrel.Dollar)
	if err := r.execOne(ctx, query); err != nil {
		return fmt.Errorf("save outbox event: %w", err)
	}
	return nil
}
