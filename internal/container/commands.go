package container

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Pkhmv16/tripGO/internal/config"
	"github.com/Pkhmv16/tripGO/internal/consumer/tripcommands"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/telemetry"
	"github.com/Pkhmv16/tripGO/internal/usecase/trip/create"
)

type commandConsumption struct {
	client      *kgo.Client
	consumer    *kafka.Consumer
	lagReader   *kafka.ConsumerLagReader
	lagInterval time.Duration
}

func (c *Container) initCommands(cfg config.Config, creator *create.Usecase) error {
	client, err := kafka.NewConsumerClient(cfg.BrokerBrokers, cfg.ConsumerGroup, cfg.TripCommandsTopic)
	if err != nil {
		return fmt.Errorf("create command consumer: %w", err)
	}
	const scope = "github.com/Pkhmv16/tripGO/internal/consumer/tripcommands"
	lagReader := kafka.NewConsumerLagReader(client, cfg.ConsumerGroup, cfg.TripCommandsTopic, cfg.ConsumerLagTimeout)
	if err := telemetry.ObserveConsumerLag(c.metrics.Meter(scope), lagReader.Latest); err != nil {
		client.Close()
		return err
	}
	handler, err := tripcommands.New(creator, kafka.NewDeadLetterPublisher(c.broker, cfg.TripCommandsDLQTopic), c.logger, c.tracing.Tracer(scope), c.metrics.Meter(scope))
	if err != nil {
		client.Close()
		return err
	}
	c.commands = &commandConsumption{
		client:      client,
		consumer:    kafka.NewConsumer(client, handler, c.logger, cfg.ConsumerWorkers, cfg.ConsumerPollErrorDelay),
		lagReader:   lagReader,
		lagInterval: cfg.OTelMetricInterval,
	}
	return nil
}

func (c *commandConsumption) start(ctx context.Context, logger *slog.Logger) func(context.Context) error {
	intake, stopIntake := context.WithCancel(ctx)
	work, stopWork := context.WithCancel(ctx)
	lagDone := make(chan struct{})
	go func() {
		defer close(lagDone)
		c.lagReader.Run(intake, c.lagInterval, logger)
	}()
	done := make(chan error, 1)
	go func() {
		err := c.consumer.Run(intake, work)
		if err != nil {
			logger.ErrorContext(ctx, "command consumer stopped", "error", err)
		}
		done <- err
	}()
	return func(shutdown context.Context) error {
		stopIntake()
		stopAtDeadline := context.AfterFunc(shutdown, stopWork)
		defer stopAtDeadline()
		defer stopWork()
		<-lagDone
		return <-done
	}
}
