package container

import (
	"context"
	"time"

	"github.com/Pkhmv16/tripGO/internal/config"
	"github.com/Pkhmv16/tripGO/internal/infra/clock"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	"github.com/Pkhmv16/tripGO/internal/infra/telemetry"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/outbox"
	outboxworker "github.com/Pkhmv16/tripGO/internal/worker/outbox"
)

func (c *Container) initKafka(cfg config.Config, tx *transaction.TxManager, repo *outbox.Repository) error {
	settings := cfg.BrokerRetry
	backoff, err := retry.NewBackoff(settings.Initial, settings.Max, settings.Multiplier, settings.Jitter)
	if err != nil {
		return err
	}
	const scope = "github.com/Pkhmv16/tripGO/internal/infra/kafka"
	meter := c.metrics.Meter(scope)
	observe, err := telemetry.NewRetryObserver(meter, "kafka.publish")
	if err != nil {
		return err
	}
	client, err := kafka.NewClient(cfg.BrokerBrokers, cfg.BrokerPublishTimeout)
	if err != nil {
		return err
	}
	policy := retry.Policy{Backoff: backoff, MaxAttempts: settings.MaxAttempts, Classify: kafka.Classify, Observe: observe}
	records := kafka.NewPublisher(client, cfg.BrokerPublishTimeout, policy)
	events, err := kafka.NewTripEventsPublisher(records, cfg.TripEventsTopic, c.tracing.Tracer(scope), meter)
	if err != nil {
		client.Close()
		return err
	}
	worker, err := outboxworker.New(tx, repo, events, backoff.Delay, cfg.OutboxBatchSize, c.logger, c.metrics.Meter("github.com/Pkhmv16/tripGO/internal/worker/outbox"))
	if err != nil {
		client.Close()
		return err
	}
	c.outbox = &outboxPublishing{worker: worker, interval: cfg.OutboxPollInterval}
	c.broker = client
	c.deadLetters = kafka.NewDeadLetterPublisher(records, cfg.TripCommandsDLQTopic)
	return nil
}

type outboxPublishing struct {
	worker   *outboxworker.Worker
	interval time.Duration
}

func (p *outboxPublishing) start(ctx context.Context) func(context.Context) error {
	intake, stopIntake := context.WithCancel(ctx)
	work, stopWork := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := clock.NewTicker(p.interval)
		defer ticker.Stop()
		p.worker.Run(intake, work, ticker.Ticks())
	}()
	return func(shutdown context.Context) error {
		stopIntake()
		defer stopWork()
		select {
		case <-done:
			return nil
		case <-shutdown.Done():
			stopWork()
			<-done
			return shutdown.Err()
		}
	}
}
