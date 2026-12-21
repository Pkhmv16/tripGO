package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/Pkhmv16/tripGO/internal/config"
	"github.com/Pkhmv16/tripGO/internal/gateway/push"
	grpcmiddleware "github.com/Pkhmv16/tripGO/internal/grpc/middleware"
	"github.com/Pkhmv16/tripGO/internal/infra/circuitbreaker"
	"github.com/Pkhmv16/tripGO/internal/infra/clock"
	"github.com/Pkhmv16/tripGO/internal/infra/ratelimit"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
	"github.com/Pkhmv16/tripGO/internal/infra/telemetry"
	triprepository "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	"github.com/Pkhmv16/tripGO/internal/worker/positions"
)

type positionPolling struct {
	queue    *positions.Queue
	scanner  *positions.Scanner
	workers  *positions.Pool
	push     *push.GRPCGateway
	interval time.Duration
}

func newPositionPolling(cfg config.Config, trips *triprepository.PgTripRepository, logger *slog.Logger, tracing trace.TracerProvider, metrics metric.MeterProvider) (*positionPolling, error) {
	const scope = "github.com/Pkhmv16/tripGO/internal/worker/positions"
	meter := metrics.Meter(scope)
	instruments, err := telemetry.NewPositionMetrics(meter)
	if err != nil {
		return nil, err
	}
	clientInterceptor, err := grpcmiddleware.Client(tracing.Tracer(scope), meter)
	if err != nil {
		return nil, err
	}
	settings := cfg.PushRetry
	backoff, err := retry.NewBackoff(settings.Initial, settings.Max, settings.Multiplier, settings.Jitter)
	if err != nil {
		return nil, fmt.Errorf("create push backoff: %w", err)
	}
	const operation = "push.send"
	observe, err := telemetry.NewRetryObserver(meter, operation)
	if err != nil {
		return nil, err
	}
	policy := retry.Policy{Backoff: backoff, MaxAttempts: settings.MaxAttempts, Classify: push.Classify, Observe: observe}
	limiter, err := ratelimit.NewBucket(cfg.PushRateLimitRPS, cfg.PushRateLimitBurst, operation, instruments.RateDecisions)
	if err != nil {
		return nil, fmt.Errorf("create push rate limiter: %w", err)
	}
	onTransition, err := telemetry.NewBreakerObserver(meter, operation)
	if err != nil {
		return nil, err
	}
	breaker, err := circuitbreaker.New(cfg.PushBreakerFailures, cfg.PushBreakerOpenFor, cfg.PushBreakerSuccesses,
		circuitbreaker.Options{IsFailure: push.IsBreakerFailure, OnTransition: onTransition})
	if err != nil {
		return nil, fmt.Errorf("create push circuit breaker: %w", err)
	}
	gateway, err := push.NewGRPC(cfg.PushGRPCAddr, cfg.PushRequestTimeout, policy, limiter, breaker, clientInterceptor)
	if err != nil {
		return nil, fmt.Errorf("create push gateway: %w", err)
	}
	queue := positions.NewQueue(cfg.PositionQueueSize)
	tracer := tracing.Tracer(scope)
	scanner := positions.NewScanner(trips, queue, cfg.PositionStaleAfter, cfg.PositionBatchSize, logger, tracer, instruments.StaleChecks, instruments.PositionRequests, instruments.RowsRead)
	workers := positions.NewPool(queue, gateway, cfg.PositionWorkers, cfg.PushRequestTimeout, logger, tracer, instruments.PositionRequests, instruments.RequestDuration)
	if err := telemetry.ObservePositionPolling(meter, queue.Len, workers.Active); err != nil {
		return nil, errors.Join(err, gateway.Close())
	}
	return &positionPolling{queue: queue, scanner: scanner, workers: workers, push: gateway, interval: cfg.PositionCheckInterval}, nil
}

func (p *positionPolling) start(ctx context.Context) func(context.Context) error {
	scanCtx, stopScanner := context.WithCancel(ctx)
	workersCtx, stopWorkers := context.WithCancel(ctx)
	scannerDone := make(chan struct{})
	workersDone := make(chan struct{})
	ticker := clock.NewTicker(p.interval)
	go func() {
		defer close(scannerDone)
		p.scanner.Run(scanCtx, ticker)
	}()
	go func() {
		defer close(workersDone)
		p.workers.Run(workersCtx)
	}()

	return func(shutdownCtx context.Context) error {
		stopAtDeadline := context.AfterFunc(shutdownCtx, stopWorkers)
		defer stopAtDeadline()
		defer stopWorkers()

		stopScanner()
		<-scannerDone
		p.queue.Close()
		<-workersDone
		if err := shutdownCtx.Err(); err != nil {
			return fmt.Errorf("drain position polling: %w", err)
		}
		return nil
	}
}
