//go:build integration

package tripcommands_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/Pkhmv16/tripGO/internal/consumer/tripcommands"
	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	tripuuid "github.com/Pkhmv16/tripGO/internal/infra/uuid"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/processedcommands"
	triprepository "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	tripidempotency "github.com/Pkhmv16/tripGO/internal/repository/postgres/tripidempotency"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripstatushistory"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
	"github.com/Pkhmv16/tripGO/internal/usecase/trip/create"
)

type commandResult struct {
	current *trip.Trip
	created bool
	err     error
}
type notifyingCreator struct {
	uc      *create.Usecase
	results chan commandResult
}

func (c notifyingCreator) CreateTripFromCommand(ctx context.Context, id string, params model.CreateTripParams) (*trip.Trip, bool, error) {
	current, created, err := c.uc.CreateTripFromCommand(ctx, id, params)
	c.results <- commandResult{current: current, created: created, err: err}
	return current, created, err
}

func newTestDLQ(t *testing.T, brokers, topic string) *kafka.DeadLetterPublisher {
	t.Helper()
	const timeout = 5 * time.Second
	producer, err := kafka.NewClient(strings.Split(brokers, ","), timeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	backoff, err := retry.NewBackoff(100*time.Millisecond, 2*time.Second, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	records := kafka.NewPublisher(producer, timeout, retry.Policy{Backoff: backoff, MaxAttempts: 3, Classify: kafka.Classify})
	return kafka.NewDeadLetterPublisher(records, topic)
}

func TestCommandFromKafkaToPostgres(t *testing.T) {
	brokers := strings.TrimSpace(os.Getenv("TEST_BROKER_BROKERS"))
	if brokers == "" {
		t.Skip("set TEST_BROKER_BROKERS to run against the tripgoctl broker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	admin, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	topic := "trip.commands.test." + uuid.NewString()
	dlq := topic + ".dlq"
	request := kmsg.NewPtrCreateTopicsRequest()
	request.Topics = []kmsg.CreateTopicsRequestTopic{{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}, {Topic: dlq, NumPartitions: 1, ReplicationFactor: 1}}
	response, err := request.RequestWith(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, current := range response.Topics {
		if err := kerr.ErrorForCode(current.ErrorCode); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		deleteRequest := kmsg.NewPtrDeleteTopicsRequest()
		deleteRequest.TopicNames = []string{topic, dlq}
		if _, err := deleteRequest.RequestWith(cleanup, admin); err != nil {
			t.Error(err)
		}
	}()
	pool := testpostgres.NewPool(t)
	const timeout = 5 * time.Second
	trips := triprepository.NewPgTripRepository(pool, timeout)
	tracer := tracenoop.NewTracerProvider().Tracer("test")
	logger := slog.New(slog.DiscardHandler)
	uc := create.New(trips, tripstatushistory.NewPgTripStatusChangeRepository(pool, timeout), tripidempotency.NewPgIdempotencyRepository(pool, timeout, time.Hour), processedcommands.New(pool, timeout), transaction.NewTxManager(pool, timeout, timeout), tripuuid.Generator{}, logger, tracer, metricnoop.Int64Counter{})
	client, err := kafka.NewConsumerClient(strings.Split(brokers, ","), "trip-test-"+uuid.NewString(), topic)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	results := make(chan commandResult, 3)
	handler, err := tripcommands.New(notifyingCreator{uc: uc, results: results}, newTestDLQ(t, brokers, dlq), logger, tracer, metricnoop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	intake, stopIntake := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- kafka.NewConsumer(client, handler, logger, 2, time.Second).Run(intake, ctx) }()
	defer func() {
		stopIntake()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var payload map[string]any
	if err := json.Unmarshal([]byte(validCommand), &payload); err != nil {
		t.Fatal(err)
	}
	payload["command_id"] = uuid.NewString()
	payload["driver_id"] = uuid.NewString()
	first, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	payload["command_id"] = uuid.NewString()
	payload["driver_id"] = uuid.NewString()
	last, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range [][]byte{first, first, []byte("{broken"), last} {
		if err := admin.ProduceSync(ctx, &kgo.Record{Topic: topic, Value: value}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	received := make([]commandResult, 0, 3)
	for range 3 {
		select {
		case result := <-results:
			received = append(received, result)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for _, result := range received {
		if result.err != nil {
			t.Fatal(result.err)
		}
	}
	if !received[0].created || received[1].created || received[0].current.Id != received[1].current.Id || !received[2].created {
		t.Fatalf("unexpected deliveries: %+v", received)
	}
	for _, index := range []int{0, 2} {
		if _, err := trips.Get(ctx, received[index].current.Id); err != nil {
			t.Fatal(err)
		}
	}
	dlqReader, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{dlq: {0: kgo.NewOffset().AtStart()}}))
	if err != nil {
		t.Fatal(err)
	}
	defer dlqReader.Close()
	fetches := dlqReader.PollRecords(ctx, 1)
	if records := fetches.Records(); len(records) != 1 || string(records[0].Value) != "{broken" {
		t.Fatalf("DLQ records=%v, errors=%v", records, fetches.Errors())
	}
}
