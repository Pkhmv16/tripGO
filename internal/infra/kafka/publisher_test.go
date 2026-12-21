package kafka_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func testPolicy(t *testing.T) retry.Policy {
	t.Helper()
	b, err := retry.NewBackoff(100*time.Millisecond, time.Second, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	return retry.Policy{Backoff: b, MaxAttempts: 3, Classify: kafka.Classify}
}

func TestPublishTripCompletedRetry(t *testing.T) {
	const step = 100 * time.Millisecond
	for _, tt := range []struct {
		name    string
		results []error
		calls   []time.Duration
		timeout time.Duration
		wantErr error
	}{
		{"leader changed", []error{fmt.Errorf("broker: %w", kerr.NotLeaderForPartition), nil}, []time.Duration{0, step}, time.Second, nil},
		{"attempts exhausted", []error{kgo.ErrRecordRetries, kgo.ErrRecordTimeout, kerr.RequestTimedOut}, []time.Duration{0, step, 3 * step}, time.Second, kerr.RequestTimedOut},
		{"authorization", []error{kerr.TopicAuthorizationFailed}, []time.Duration{0}, time.Second, kerr.TopicAuthorizationFailed},
		{"closed", []error{kgo.ErrClientClosed}, []time.Duration{0}, time.Second, kgo.ErrClientClosed},
		{"deadline during backoff", []error{kerr.RequestTimedOut, kerr.RequestTimedOut}, []time.Duration{0, step}, 2 * step, context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := NewMockproducer(gomock.NewController(t))
				records := kafka.NewPublisher(client, tt.timeout, testPolicy(t))
				publisher, err := kafka.NewTripEventsPublisher(records, "trip.events.v1",
					tracenoop.NewTracerProvider().Tracer("test"), metricnoop.NewMeterProvider().Meter("test"))
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				var calls []time.Duration
				var first kgo.Record
				client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).Times(len(tt.calls)).
					DoAndReturn(func(ctx context.Context, batch ...*kgo.Record) kgo.ProduceResults {
						if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(start.Add(tt.timeout)) {
							t.Fatalf("unexpected deadline %v", deadline)
						}
						record := batch[0]
						if len(calls) == 0 {
							first = *record
						}
						if !reflect.DeepEqual(first, *record) {
							t.Fatal("record changed between attempts")
						}
						record.Offset = 42
						result := tt.results[len(calls)]
						calls = append(calls, time.Since(start))
						return kgo.ProduceResults{{Record: record, Err: result}}
					})
				event := model.OutboxEvent{ID: "same-id", EventType: model.TripCompletedEventType, AggregateID: "trip", Payload: []byte("{}")}
				err = publisher.Publish(t.Context(), event)
				if !errors.Is(err, tt.wantErr) || !slices.Equal(calls, tt.calls) {
					t.Fatalf("err %v, attempts at %v, want %v at %v", err, calls, tt.wantErr, tt.calls)
				}
			})
		})
	}
}

func TestDeadLetterRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewMockproducer(gomock.NewController(t))
		records := kafka.NewPublisher(client, time.Second, testPolicy(t))
		dlq := kafka.NewDeadLetterPublisher(records, "trip.commands.v1.dlq")
		original := &kgo.Record{Topic: testCommandsTopic, Value: []byte("invalid")}
		var first kgo.Record
		gomock.InOrder(
			client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, batch ...*kgo.Record) kgo.ProduceResults {
				first = *batch[0]
				return kgo.ProduceResults{{Err: kerr.NotEnoughReplicas}}
			}),
			client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, batch ...*kgo.Record) kgo.ProduceResults {
				if !reflect.DeepEqual(first, *batch[0]) {
					t.Fatal("DLQ record changed between attempts")
				}
				return kgo.ProduceResults{{Record: batch[0]}}
			}),
		)
		if err := dlq.Publish(t.Context(), original, "invalid_request", errors.New("invalid JSON")); err != nil {
			t.Fatal(err)
		}
	})
}
