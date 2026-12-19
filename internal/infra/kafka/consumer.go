package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type Consumer struct {
	client         consumerClient
	handler        commandHandler
	logger         *slog.Logger
	parallelism    int
	pollErrorDelay time.Duration
}

func NewConsumerClient(brokers []string, group, topic string) (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.RequiredAcks(kgo.AllISRAcks()), kgo.AllowIdempotentProduceCancellation())
}

func NewConsumer(client consumerClient, handler commandHandler, logger *slog.Logger, parallelism int, pollErrorDelay time.Duration) *Consumer {
	return &Consumer{client: client, handler: handler, logger: logger, parallelism: parallelism, pollErrorDelay: pollErrorDelay}
}

func (c *Consumer) Run(intake, work context.Context) error {
	paused := make(map[partitionKey]time.Time)
	for intake.Err() == nil {
		fetches := c.poll(intake, paused)
		if intake.Err() != nil {
			c.client.AllowRebalance()
			return nil
		}
		if fetches.IsClientClosed() {
			c.client.AllowRebalance()
			return kgo.ErrClientClosed
		}
		for _, failure := range c.processBatch(intake, work, fetches) {
			record := failure.record
			c.client.PauseFetchPartitions(map[string][]int32{record.Topic: {record.Partition}})
			c.client.SetOffsets(map[string]map[int32]kgo.EpochOffset{
				record.Topic: {record.Partition: {Epoch: record.LeaderEpoch, Offset: record.Offset}},
			})
			paused[partitionKey{record.Topic, record.Partition}] = time.Now().Add(c.pollErrorDelay)
			c.logger.ErrorContext(work, "command partition paused", "topic", record.Topic, "partition", record.Partition, "offset", record.Offset, "error", failure.err)
		}
		c.client.AllowRebalance()
		if hasPollError(fetches) {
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

type partitionKey struct {
	topic     string
	partition int32
}

func (c *Consumer) poll(ctx context.Context, paused map[partitionKey]time.Time) kgo.Fetches {
	now := time.Now()
	var next time.Time
	for key, until := range paused {
		if !until.After(now) {
			c.client.ResumeFetchPartitions(map[string][]int32{key.topic: {key.partition}})
			delete(paused, key)
		} else if next.IsZero() || until.Before(next) {
			next = until
		}
	}
	if next.IsZero() {
		return c.client.PollRecords(ctx, c.parallelism)
	}
	ctx, cancel := context.WithDeadline(ctx, next)
	defer cancel()
	return c.client.PollRecords(ctx, c.parallelism)
}

func hasPollError(fetches kgo.Fetches) bool {
	for _, failure := range fetches.Errors() {
		if !errors.Is(failure.Err, context.DeadlineExceeded) {
			return true
		}
	}
	return false
}

type partitionFailure struct {
	record *kgo.Record
	err    error
}

func (c *Consumer) processBatch(intake, work context.Context, fetches kgo.Fetches) []partitionFailure {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failures []partitionFailure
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
					failures = append(failures, partitionFailure{record: record, err: err})
					mu.Unlock()
					return
				}
			}
		})
	})
	wg.Wait()
	return failures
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
