package kafka_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
)

const testCommandsTopic = "trip.commands.v1"

func commandFetches(records ...*kgo.Record) kgo.Fetches {
	return kgo.Fetches{{Topics: []kgo.FetchTopic{{Topic: testCommandsTopic, Partitions: []kgo.FetchPartition{{Partition: records[0].Partition, Records: records}}}}}}
}

func TestConsumerCommitOrder(t *testing.T) {
	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockcommandHandler(ctrl)
	intake, stop := context.WithCancel(t.Context())
	defer stop()
	first := &kgo.Record{Topic: testCommandsTopic, Offset: 1}
	second := &kgo.Record{Topic: first.Topic, Offset: 2}
	gomock.InOrder(
		client.EXPECT().PollRecords(intake, 2).Return(commandFetches(first, second)),
		handler.EXPECT().Handle(t.Context(), first).Return(nil),
		client.EXPECT().CommitRecords(t.Context(), first).Return(nil),
		handler.EXPECT().Handle(t.Context(), second).Return(nil),
		client.EXPECT().CommitRecords(t.Context(), second).DoAndReturn(func(context.Context, ...*kgo.Record) error { stop(); return nil }),
		client.EXPECT().AllowRebalance(),
	)
	if err := kafka.NewConsumer(client, handler, slog.New(slog.DiscardHandler), 2, time.Second).Run(intake, t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerIsolatesFailedPartition(t *testing.T) {
	failure := errors.New("DLQ publish failed")
	tests := []struct {
		name  string
		setup func(*MockconsumerClient, *MockcommandHandler, *kgo.Record)
	}{
		{name: "handler failure", setup: func(client *MockconsumerClient, handler *MockcommandHandler, record *kgo.Record) {
			handler.EXPECT().Handle(gomock.Any(), record).Return(failure)
		}},
		{name: "commit failure", setup: func(client *MockconsumerClient, handler *MockcommandHandler, record *kgo.Record) {
			gomock.InOrder(handler.EXPECT().Handle(gomock.Any(), record).Return(nil), client.EXPECT().CommitRecords(gomock.Any(), record).Return(failure))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := NewMockconsumerClient(ctrl)
			handler := NewMockcommandHandler(ctrl)
			intake, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			record := &kgo.Record{Topic: testCommandsTopic, Offset: 1, LeaderEpoch: 3}
			next := &kgo.Record{Topic: testCommandsTopic, Offset: 2}
			healthy := &kgo.Record{Topic: testCommandsTopic, Partition: 1, Offset: 5}
			partition := map[string][]int32{testCommandsTopic: {0}}
			firstPoll := client.EXPECT().PollRecords(intake, 2).Return(commandFetches(record, next))
			tt.setup(client, handler, record)
			gomock.InOrder(
				firstPoll,
				client.EXPECT().PauseFetchPartitions(partition).Return(partition),
				client.EXPECT().SetOffsets(map[string]map[int32]kgo.EpochOffset{
					testCommandsTopic: {0: {Epoch: 3, Offset: 1}},
				}),
				client.EXPECT().AllowRebalance(),
				client.EXPECT().PollRecords(gomock.Any(), 2).Return(commandFetches(healthy)),
				handler.EXPECT().Handle(gomock.Any(), healthy).Return(nil),
				client.EXPECT().CommitRecords(gomock.Any(), healthy).Return(nil),
				client.EXPECT().AllowRebalance(),
				client.EXPECT().PollRecords(gomock.Any(), 2).DoAndReturn(func(ctx context.Context, _ int) kgo.Fetches {
					<-ctx.Done()
					return kgo.Fetches{{Topics: []kgo.FetchTopic{{Partitions: []kgo.FetchPartition{{Err: ctx.Err()}}}}}}
				}),
				client.EXPECT().AllowRebalance(),
				client.EXPECT().ResumeFetchPartitions(partition),
				client.EXPECT().PollRecords(intake, 2).Return(commandFetches(record, next)),
				handler.EXPECT().Handle(gomock.Any(), record).Return(nil),
				client.EXPECT().CommitRecords(gomock.Any(), record).Return(nil),
				handler.EXPECT().Handle(gomock.Any(), next).Return(nil),
				client.EXPECT().CommitRecords(gomock.Any(), next).DoAndReturn(func(context.Context, ...*kgo.Record) error { stop(); return nil }),
				client.EXPECT().AllowRebalance(),
			)
			if err := kafka.NewConsumer(client, handler, slog.New(slog.DiscardHandler), 2, time.Second).Run(intake, t.Context()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConsumerDrainsCurrentRecord(t *testing.T) {
	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockcommandHandler(ctrl)
	intake, stop := context.WithCancel(t.Context())
	defer stop()
	record := &kgo.Record{Offset: 1}
	client.EXPECT().PollRecords(intake, 2).Return(commandFetches(record, &kgo.Record{Offset: 2}))
	gomock.InOrder(
		handler.EXPECT().Handle(t.Context(), record).DoAndReturn(func(ctx context.Context, _ *kgo.Record) error { stop(); return ctx.Err() }),
		client.EXPECT().CommitRecords(t.Context(), record).Return(nil),
		client.EXPECT().AllowRebalance(),
	)
	if err := kafka.NewConsumer(client, handler, slog.New(slog.DiscardHandler), 2, time.Second).Run(intake, t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerProcessesPartitionsIndependently(t *testing.T) {
	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockcommandHandler(ctrl)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	intake, stop := context.WithCancel(ctx)
	defer stop()
	partitions := make([]kgo.FetchPartition, 3)
	for i := range partitions {
		partitions[i] = kgo.FetchPartition{Partition: int32(i), Records: []*kgo.Record{
			{Topic: testCommandsTopic, Partition: int32(i), Offset: 0},
			{Topic: testCommandsTopic, Partition: int32(i), Offset: 1},
		}}
	}
	client.EXPECT().PollRecords(intake, 2).Return(kgo.Fetches{{Topics: []kgo.FetchTopic{{Topic: testCommandsTopic, Partitions: partitions}}}})
	started := make(chan struct{}, 3)
	release := make(chan struct{})
	var active, committed atomic.Int64
	var offsets [3]atomic.Int64
	handler.EXPECT().Handle(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, record *kgo.Record) error {
		if current := active.Add(1); current > 2 {
			t.Errorf("active handlers = %d, want <= 2", current)
		}
		defer active.Add(-1)
		if !offsets[record.Partition].CompareAndSwap(record.Offset, record.Offset+1) {
			t.Error("partition processed out of order")
		}
		if record.Offset == 0 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}).Times(6)
	client.EXPECT().CommitRecords(ctx, gomock.Any()).DoAndReturn(func(context.Context, ...*kgo.Record) error {
		if committed.Add(1) == 6 {
			stop()
		}
		return nil
	}).Times(6)
	client.EXPECT().AllowRebalance()
	done := make(chan error, 1)
	go func() {
		done <- kafka.NewConsumer(client, handler, slog.New(slog.DiscardHandler), 2, time.Second).Run(intake, ctx)
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("partitions did not start concurrently")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
