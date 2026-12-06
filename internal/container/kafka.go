package container

import (
	"github.com/Pkhmv16/tripGO/internal/config"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
)

func (c *Container) initKafka(cfg config.Config) (*kafka.TripEventsPublisher, error) {
	client, err := kafka.NewClient(cfg.BrokerBrokers, cfg.BrokerPublishTimeout)
	if err != nil {
		return nil, err
	}
	const scope = "github.com/Pkhmv16/tripGO/internal/infra/kafka"
	publisher, err := kafka.NewTripEventsPublisher(client, cfg.TripEventsTopic, cfg.BrokerPublishTimeout, c.tracing.Tracer(scope), c.metrics.Meter(scope))
	if err != nil {
		client.Close()
		return nil, err
	}
	c.broker = client
	return publisher, nil
}
