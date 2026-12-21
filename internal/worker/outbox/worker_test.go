package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	"github.com/Pkhmv16/tripGO/internal/model"
	"github.com/Pkhmv16/tripGO/internal/worker/outbox"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m, goleak.IgnoreAnyFunction("github.com/Microsoft/go-winio.ioCompletionProcessor"))
}

type fixture struct {
	repo   *Mockrepository
	pub    *Mockpublisher
	worker *outbox.Worker
}

func setup(t *testing.T, batches int) fixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).Times(batches).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
		return fn(ctx)
	})
	repo := NewMockrepository(ctrl)
	pub := NewMockpublisher(ctrl)
	backoff, err := retry.NewBackoff(time.Second, time.Minute, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := outbox.New(tx, repo, pub, backoff.Delay, 2, slog.New(slog.DiscardHandler), noop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	return fixture{repo: repo, pub: pub, worker: worker}
}

func TestProcessBatch(t *testing.T) {
	first := model.OutboxEvent{ID: "first", AggregateID: "trip1", Attempts: 2}
	second := model.OutboxEvent{ID: "second", AggregateID: "trip2"}
	dbErr := errors.New("update failed")
	brokerErr := errors.New("unavailable")
	ctx := t.Context()
	tests := []struct {
		name    string
		expect  func(f fixture)
		wantErr error
	}{
		{name: "defer failed event and continue with other trip", expect: func(f fixture) {
			gomock.InOrder(
				f.pub.EXPECT().Publish(ctx, first).Return(brokerErr),
				f.repo.EXPECT().MarkFailed(ctx, first.ID, brokerErr.Error(), 4*time.Second),
				f.pub.EXPECT().Publish(ctx, second),
				f.repo.EXPECT().MarkPublished(ctx, second.ID),
			)
		}},
		{name: "rollback on failure to persist retry", expect: func(f fixture) {
			f.pub.EXPECT().Publish(ctx, first).Return(brokerErr)
			f.repo.EXPECT().MarkFailed(ctx, first.ID, brokerErr.Error(), 4*time.Second).Return(dbErr)
		}, wantErr: dbErr},
		{name: "rollback on failure to mark published", expect: func(f fixture) {
			f.pub.EXPECT().Publish(ctx, first)
			f.repo.EXPECT().MarkPublished(ctx, first.ID).Return(dbErr)
		}, wantErr: dbErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setup(t, 1)
			f.repo.EXPECT().FetchPending(ctx, 2).Return([]model.OutboxEvent{first, second}, nil)
			tt.expect(f)
			if err := f.worker.ProcessBatch(ctx); !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestRunStopsWhileWaitingForTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := setup(t, 0)
		intake, stop := context.WithCancel(t.Context())
		defer stop()
		ticks := make(chan time.Time)
		done := make(chan struct{})
		go func() {
			defer close(done)
			f.worker.Run(intake, t.Context(), ticks)
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("worker stopped before cancellation")
		default:
		}
		stop()
		synctest.Wait()
		select {
		case <-done:
		default:
			close(ticks)
			t.Fatal("worker did not stop after cancellation")
		}
	})
}

func TestRunContinuesAfterFetchError(t *testing.T) {
	f := setup(t, 2)
	ctx := t.Context()
	intake, stop := context.WithCancel(ctx)
	defer stop()
	ticks := make(chan time.Time, 2)
	ticks <- time.Now()
	ticks <- time.Now()
	close(ticks)
	event := model.OutboxEvent{ID: "event"}
	gomock.InOrder(
		f.repo.EXPECT().FetchPending(ctx, 2).Return(nil, errors.New("database unavailable")),
		f.repo.EXPECT().PendingStats(ctx),
		f.repo.EXPECT().FetchPending(ctx, 2).Return([]model.OutboxEvent{event}, nil),
		f.pub.EXPECT().Publish(ctx, event).Do(func(context.Context, model.OutboxEvent) { stop() }),
		f.repo.EXPECT().MarkPublished(ctx, event.ID),
		f.repo.EXPECT().PendingStats(ctx),
	)
	f.worker.Run(intake, ctx, ticks)
}
