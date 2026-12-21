//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package outbox_test
package outbox

import (
	"context"
	"time"

	"github.com/Pkhmv16/tripGO/internal/model"
)

type repository interface {
	FetchPending(context.Context, int) ([]model.OutboxEvent, error)
	MarkPublished(context.Context, string) error
	MarkFailed(context.Context, string, string, time.Duration) error
	PendingStats(context.Context) (int64, float64, error)
}

type publisher interface {
	Publish(context.Context, model.OutboxEvent) error
}

type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
