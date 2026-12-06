package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

type ConsumerLagReader struct {
	admin   *kadm.Client
	group   string
	topic   string
	timeout time.Duration
}

func NewConsumerLagReader(client *kgo.Client, group, topic string, timeout time.Duration) *ConsumerLagReader {
	return &ConsumerLagReader{admin: kadm.NewClient(client), group: group, topic: topic, timeout: timeout}
}

func (r *ConsumerLagReader) CountLag(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	committed, err := r.admin.FetchOffsetsForTopics(ctx, r.group, r.topic)
	if err != nil {
		return 0, fmt.Errorf("fetch committed command offsets: %w", err)
	}
	starts, err := r.admin.ListStartOffsets(ctx, r.topic)
	if err != nil {
		return 0, fmt.Errorf("fetch command start offsets: %w", err)
	}
	if err := starts.Error(); err != nil {
		return 0, fmt.Errorf("command start offsets: %w", err)
	}
	ends, err := r.admin.ListEndOffsets(ctx, r.topic)
	if err != nil {
		return 0, fmt.Errorf("fetch command end offsets: %w", err)
	}
	if err := ends.Error(); err != nil {
		return 0, fmt.Errorf("command end offsets: %w", err)
	}
	var lag int64
	for partition, end := range ends[r.topic] {
		start, startOK := starts.Lookup(r.topic, partition)
		offset, offsetOK := committed.Lookup(r.topic, partition)
		if !startOK || !offsetOK {
			return 0, fmt.Errorf("missing command offsets for partition %d", partition)
		}
		position := max(start.Offset, offset.At)
		lag += max(int64(0), end.Offset-position)
	}
	return lag, nil
}
