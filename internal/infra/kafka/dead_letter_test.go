package kafka_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
)

func TestDeadLetterPublish(t *testing.T) {
	original := &kgo.Record{Topic: testCommandsTopic, Partition: 2, Offset: 17, Key: []byte("driver"), Value: []byte("invalid JSON"), Headers: []kgo.RecordHeader{{Key: "custom", Value: []byte("preserved")}}}
	client := NewMockproducer(gomock.NewController(t))
	cause := errors.New("invalid request")
	client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
		record := records[0]
		if record.Topic != "trip.commands.v1.dlq" || !reflect.DeepEqual(record.Key, original.Key) || !reflect.DeepEqual(record.Value, original.Value) {
			t.Errorf("incorrect DLQ record: %+v", record)
		}
		headers := map[string]string{}
		for _, header := range record.Headers {
			headers[header.Key] = string(header.Value)
		}
		for key, want := range map[string]string{"custom": "preserved", "dlq.reason": "invalid_request", "dlq.error": cause.Error(), "dlq.original_topic": original.Topic, "dlq.original_partition": "2", "dlq.original_offset": "17"} {
			if headers[key] != want {
				t.Errorf("header %s=%q, want %q", key, headers[key], want)
			}
		}
		if _, err := time.Parse(time.RFC3339Nano, headers["dlq.occurred_at"]); err != nil {
			t.Error(err)
		}
		return kgo.ProduceResults{{Record: record}}
	})
	records := kafka.NewPublisher(client, time.Second, testPolicy(t))
	if err := kafka.NewDeadLetterPublisher(records, "trip.commands.v1.dlq").Publish(t.Context(), original, "invalid_request", cause); err != nil {
		t.Fatal(err)
	}
	if len(original.Headers) != 1 {
		t.Fatal("original headers mutated")
	}
}
