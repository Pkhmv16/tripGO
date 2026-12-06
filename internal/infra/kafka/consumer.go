package kafka

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type Consumer struct {
	client         consumerClient
	handler        commandHandler
	parallelism    int
	pollErrorDelay time.Duration
}

func NewConsumerClient(brokers []string, group, topic string) (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.RequiredAcks(kgo.AllISRAcks()), kgo.AllowIdempotentProduceCancellation())
}

func NewConsumer(client consumerClient, handler commandHandler, parallelism int, pollErrorDelay time.Duration) *Consumer {
	return &Consumer{client: client, handler: handler, parallelism: parallelism, pollErrorDelay: pollErrorDelay}
}

func (c *Consumer) Run(intake, work context.Context) error {
	for intake.Err() == nil {
		fetches := c.client.PollRecords(intake, c.parallelism)
		if intake.Err() != nil {
			c.client.AllowRebalance()
			return nil
		}
		err := c.processBatch(intake, work, fetches)
		c.client.AllowRebalance()
		if err != nil {
			return err
		}
		if len(fetches.Errors()) != 0 {
			timer := time.NewTimer(c.pollErrorDelay)
			select {
			case <-intake.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
	}
	return nil
}

func (c *Consumer) processBatch(intake, work context.Context, fetches kgo.Fetches) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var batchErr error
	semaphore := make(chan struct{}, c.parallelism)
	fetches.EachPartition(func(partition kgo.FetchTopicPartition) {
		if len(partition.Records) == 0 {
			return
		}
		wg.Go(func() {
			select {
			case semaphore <- struct{}{}:
			case <-intake.Done():
				return
			}
			defer func() { <-semaphore }()
			for _, record := range partition.Records {
				if intake.Err() != nil {
					return
				}
				if err := c.processRecord(work, record); err != nil {
					mu.Lock()
					batchErr = errors.Join(batchErr, err)
					mu.Unlock()
					return
				}
			}
		})
	})
	wg.Wait()
	return batchErr
}

func (c *Consumer) processRecord(ctx context.Context, record *kgo.Record) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("command handler panic: %v", value)
		}
	}()
	if err := c.handler.Handle(ctx, record); err != nil {
		return fmt.Errorf("handle command: %w", err)
	}
	if err := c.client.CommitRecords(ctx, record); err != nil {
		return fmt.Errorf("commit command offset: %w", err)
	}
	return nil
}
