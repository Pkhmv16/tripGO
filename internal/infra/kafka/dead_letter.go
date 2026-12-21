package kafka

import (
	"context"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type DeadLetterPublisher struct {
	publisher *Publisher
	topic     string
}

func NewDeadLetterPublisher(publisher *Publisher, topic string) *DeadLetterPublisher {
	return &DeadLetterPublisher{publisher: publisher, topic: topic}
}

func (p *DeadLetterPublisher) Publish(ctx context.Context, original *kgo.Record, reason string, cause error) error {
	headers := append([]kgo.RecordHeader(nil), original.Headers...)
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(cause.Error())},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(original.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(original.Partition), 10))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(original.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339Nano))},
	)
	return p.publisher.publish(ctx, kgo.Record{Topic: p.topic, Key: original.Key, Value: original.Value, Headers: headers})
}
