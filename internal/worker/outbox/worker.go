package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Pkhmv16/tripGO/internal/model"
)

type Worker struct {
	tx        txManager
	repo      repository
	publisher publisher
	delay     func(int) time.Duration
	batchSize int
	logger    *slog.Logger
	pending   metric.Int64Gauge
	age       metric.Float64Histogram
	published metric.Int64Counter
}

func New(tx txManager, repo repository, pub publisher, delay func(int) time.Duration, batchSize int, logger *slog.Logger, meter metric.Meter) (*Worker, error) {
	pending, err := meter.Int64Gauge("tripgo.outbox.pending")
	if err != nil {
		return nil, fmt.Errorf("create outbox pending gauge: %w", err)
	}
	age, err := meter.Float64Histogram("tripgo.outbox.age", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create outbox age histogram: %w", err)
	}
	published, err := meter.Int64Counter("tripgo.outbox.published")
	if err != nil {
		return nil, fmt.Errorf("create outbox published counter: %w", err)
	}
	return &Worker{tx: tx, repo: repo, publisher: pub, delay: delay, batchSize: batchSize, logger: logger, pending: pending, age: age, published: published}, nil
}

func (w *Worker) Run(intake, work context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-intake.Done():
			return
		case <-work.Done():
			return
		case _, ok := <-ticks:
			if !ok || intake.Err() != nil || work.Err() != nil {
				return
			}
			w.poll(work)
		}
	}
}

func (w *Worker) poll(ctx context.Context) {
	defer func() {
		if v := recover(); v != nil {
			w.logger.ErrorContext(ctx, "outbox publisher panic", "panic", v, "stack", string(debug.Stack()))
		}
	}()
	if err := w.ProcessBatch(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "outbox batch failed", "error", err)
	}
	if ctx.Err() != nil {
		return
	}
	count, age, err := w.repo.PendingStats(ctx)
	if err != nil {
		w.logger.ErrorContext(ctx, "outbox stats failed", "error", err)
		return
	}
	w.pending.Record(ctx, count)
	if count > 0 {
		w.age.Record(ctx, age)
	}
}

func (w *Worker) ProcessBatch(ctx context.Context) error {
	return w.tx.Do(ctx, func(ctx context.Context) error {
		events, err := w.repo.FetchPending(ctx, w.batchSize)
		if err != nil {
			return err
		}
		for _, event := range events {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := w.send(ctx, event); err != nil {
				return fmt.Errorf("update outbox event %s: %w", event.ID, err)
			}
		}
		return nil
	})
}

func (w *Worker) send(ctx context.Context, event model.OutboxEvent) error {
	err := w.publisher.Publish(ctx, event)
	if err == nil {
		w.published.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "ok")))
		return w.repo.MarkPublished(ctx, event.ID)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w.published.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "error")))
	delay := w.delay(event.Attempts)
	w.logger.WarnContext(ctx, "outbox publish failed", "event_id", event.ID, "attempt", event.Attempts+1, "retry_delay", delay, "error", err)
	return w.repo.MarkFailed(ctx, event.ID, err.Error(), delay)
}
