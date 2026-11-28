package positions_test

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/worker/positions"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestScannerContinuesAfterPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := NewMockstaleTripRepository(ctrl)
		queue := NewMockqueue(ctrl)
		ticker := NewMockticker(ctrl)
		ticks := make(chan time.Time)
		ticker.EXPECT().Ticks().Return((<-chan time.Time)(ticks))
		ticker.EXPECT().Stop()
		candidate := trip.PositionCandidate{TripID: "after-scan-panic"}
		gomock.InOrder(
			repo.EXPECT().ListStaleTrips(gomock.Any(), time.Minute, 100, nil).
				DoAndReturn(func(context.Context, time.Duration, int, *trip.PositionCursor) ([]trip.PositionCandidate, error) {
					panic("repository panic")
				}),
			repo.EXPECT().ListStaleTrips(gomock.Any(), time.Minute, 100, nil).
				Return([]trip.PositionCandidate{candidate}, nil),
			queue.EXPECT().TryEnqueue(gomock.Any(), candidate).Return(positions.Queued),
		)
		scanner := positions.NewScanner(repo, queue, time.Minute, 100, slog.New(slog.DiscardHandler),
			tracenoop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{}, metricnoop.Int64Counter{}, metricnoop.Int64Histogram{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			scanner.Run(t.Context(), ticker)
		}()
		for range 2 {
			ticks <- time.Now()
			synctest.Wait()
		}
		close(ticks)
		<-done
	})
}

func TestScannerDeduplicatesTripsAcrossTicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := NewMockstaleTripRepository(ctrl)
		ticker := NewMockticker(ctrl)
		ticks := make(chan time.Time)
		ticker.EXPECT().Ticks().Return((<-chan time.Time)(ticks))
		ticker.EXPECT().Stop()
		candidate := trip.PositionCandidate{TripID: "repeated"}
		repo.EXPECT().ListStaleTrips(gomock.Any(), time.Minute, 100, nil).
			Return([]trip.PositionCandidate{candidate}, nil).Times(2)
		queue := positions.NewQueue(2)
		defer queue.Close()
		scanner := positions.NewScanner(repo, queue, time.Minute, 100, slog.New(slog.DiscardHandler),
			tracenoop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{}, metricnoop.Int64Counter{}, metricnoop.Int64Histogram{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			scanner.Run(ctx, ticker)
		}()

		for range 2 {
			ticks <- time.Now()
			synctest.Wait()
		}
		cancel()
		<-done
		if got := queue.Len(); got != 1 {
			t.Fatalf("queued tasks after two ticks = %d, want 1", got)
		}

		push := NewMockpushGateway(ctrl)
		push.EXPECT().RequestPosition(gomock.Any(), candidate).Return(nil)
		queue.Close()
		newTestPool(queue, push, 1).Run(t.Context())
	})
}

func TestScannerContinuesAfterQueueFills(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := NewMockstaleTripRepository(ctrl)
		ticker := NewMockticker(ctrl)
		ticks := make(chan time.Time)
		ticker.EXPECT().Ticks().Return((<-chan time.Time)(ticks))
		ticker.EXPECT().Stop()
		candidates := []trip.PositionCandidate{{TripID: "retained"}, {TripID: "overflow"}}
		repo.EXPECT().ListStaleTrips(gomock.Any(), time.Minute, 100, nil).Return(candidates, nil).Times(2)
		queue := positions.NewQueue(1)
		defer queue.Close()
		scanner := positions.NewScanner(repo, queue, time.Minute, 100, slog.New(slog.DiscardHandler),
			tracenoop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{}, metricnoop.Int64Counter{}, metricnoop.Int64Histogram{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			scanner.Run(ctx, ticker)
		}()

		ticks <- time.Now()
		synctest.Wait()
		if got := queue.Len(); got != 1 {
			t.Fatalf("queue length = %d, want 1", got)
		}
		ticks <- time.Now()
		synctest.Wait()
		cancel()
		<-done

		push := NewMockpushGateway(ctrl)
		push.EXPECT().RequestPosition(gomock.Any(), candidates[0]).Return(nil)
		queue.Close()
		newTestPool(queue, push, 1).Run(t.Context())
	})
}

func TestScannerProcessesTicksSequentiallyAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := NewMockstaleTripRepository(ctrl)
		queue := NewMockqueue(ctrl)
		ticker := NewMockticker(ctrl)
		ticks := make(chan time.Time, 1)
		ticker.EXPECT().Ticks().Return((<-chan time.Time)(ticks))
		ticker.EXPECT().Stop()

		const staleAfter = time.Minute
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		firstScan := make(chan struct{})
		candidates := []trip.PositionCandidate{
			{TripID: "first"}, {TripID: "second"}, {TripID: "third"},
		}
		var queries atomic.Int32
		gomock.InOrder(
			repo.EXPECT().ListStaleTrips(gomock.Any(), staleAfter, 100, nil).DoAndReturn(func(scanCtx context.Context, _ time.Duration, _ int, _ *trip.PositionCursor) ([]trip.PositionCandidate, error) {
				queries.Add(1)
				select {
				case <-firstScan:
					return candidates, nil
				case <-scanCtx.Done():
					return nil, scanCtx.Err()
				}
			}),
			queue.EXPECT().TryEnqueue(gomock.Any(), candidates[0]).Return(positions.Queued),
			queue.EXPECT().TryEnqueue(gomock.Any(), candidates[1]).Return(positions.Duplicate),
			queue.EXPECT().TryEnqueue(gomock.Any(), candidates[2]).Return(positions.Dropped),
			repo.EXPECT().ListStaleTrips(gomock.Any(), staleAfter, 100, nil).DoAndReturn(func(scanCtx context.Context, _ time.Duration, _ int, _ *trip.PositionCursor) ([]trip.PositionCandidate, error) {
				queries.Add(1)
				<-scanCtx.Done()
				return nil, scanCtx.Err()
			}),
		)

		scanner := positions.NewScanner(repo, queue, staleAfter, 100, slog.New(slog.DiscardHandler),
			tracenoop.NewTracerProvider().Tracer("test"), metricnoop.Int64Counter{}, metricnoop.Int64Counter{}, metricnoop.Int64Histogram{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			scanner.Run(ctx, ticker)
		}()

		ticks <- time.Now()
		synctest.Wait()
		ticks <- time.Now()
		synctest.Wait()
		if got := queries.Load(); got != 1 {
			t.Fatalf("while the first scan is blocked, got %d queries, want 1", got)
		}

		close(firstScan)
		synctest.Wait()
		if got := queries.Load(); got != 2 {
			t.Fatalf("after the first scan completes, got %d queries, want 2", got)
		}
		cancel()
		<-done
	})
}
