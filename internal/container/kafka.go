package container

import (
	"github.com/Pkhmv16/tripGO/internal/config"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	"github.com/Pkhmv16/tripGO/internal/infra/telemetry"
)

func (c *Container) initKafka(cfg config.Config) (*kafka.TripEventsPublisher, error) {
	settings := cfg.BrokerRetry
	backoff, err := retry.NewBackoff(settings.Initial, settings.Max, settings.Multiplier, settings.Jitter)
	if err != nil {
		return nil, err
	}
	const scope = "github.com/Pkhmv16/tripGO/internal/infra/kafka"
	meter := c.metrics.Meter(scope)
	observe, err := telemetry.NewRetryObserver(meter, "kafka.publish")
	if err != nil {
		return nil, err
	}
	client, err := kafka.NewClient(cfg.BrokerBrokers, cfg.BrokerPublishTimeout)
	if err != nil {
		return nil, err
	}
	policy := retry.Policy{Backoff: backoff, MaxAttempts: settings.MaxAttempts, Classify: kafka.Classify, Observe: observe}
	records := kafka.NewPublisher(client, cfg.BrokerPublishTimeout, policy)
	publisher, err := kafka.NewTripEventsPublisher(records, cfg.TripEventsTopic, c.tracing.Tracer(scope), meter)
	if err != nil {
		client.Close()
		return nil, err
	}
	c.broker = client
	c.deadLetters = kafka.NewDeadLetterPublisher(records, cfg.TripCommandsDLQTopic)
	return publisher, nil
}
