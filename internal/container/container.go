package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	grpchealth "google.golang.org/grpc/health"

	"github.com/Pkhmv16/tripGO/internal/config"
	api "github.com/Pkhmv16/tripGO/internal/generated"
	grpctrip "github.com/Pkhmv16/tripGO/internal/grpc/trip"
	grpcaddposition "github.com/Pkhmv16/tripGO/internal/grpc/trip/addposition"
	grpccreate "github.com/Pkhmv16/tripGO/internal/grpc/trip/create"
	grpcfinish "github.com/Pkhmv16/tripGO/internal/grpc/trip/finish"
	grpcget "github.com/Pkhmv16/tripGO/internal/grpc/trip/get"
	grpclistpositions "github.com/Pkhmv16/tripGO/internal/grpc/trip/listpositions"
	transport "github.com/Pkhmv16/tripGO/internal/http"
	"github.com/Pkhmv16/tripGO/internal/http/domainerror"
	"github.com/Pkhmv16/tripGO/internal/http/middleware"
	"github.com/Pkhmv16/tripGO/internal/http/probe/health"
	"github.com/Pkhmv16/tripGO/internal/http/probe/ready"
	"github.com/Pkhmv16/tripGO/internal/http/trip/create"
	"github.com/Pkhmv16/tripGO/internal/http/trip/finish"
	"github.com/Pkhmv16/tripGO/internal/http/trip/get"
	"github.com/Pkhmv16/tripGO/internal/http/trip/listpositions"
	"github.com/Pkhmv16/tripGO/internal/http/trip/saveposition"
	"github.com/Pkhmv16/tripGO/internal/infra/kafka"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres"
	"github.com/Pkhmv16/tripGO/internal/infra/postgres/transaction"
	"github.com/Pkhmv16/tripGO/internal/infra/telemetry"
	"github.com/Pkhmv16/tripGO/internal/infra/uuid"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/outbox"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/processedcommands"
	triprepository "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	tripidempotency "github.com/Pkhmv16/tripGO/internal/repository/postgres/tripidempotency"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripposition"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripstatushistory"
	createusecase "github.com/Pkhmv16/tripGO/internal/usecase/trip/create"
	finishusecase "github.com/Pkhmv16/tripGO/internal/usecase/trip/finish"
	getusecase "github.com/Pkhmv16/tripGO/internal/usecase/trip/get"
	listpositionsusecase "github.com/Pkhmv16/tripGO/internal/usecase/trip/listpositions"
	savepositionusecase "github.com/Pkhmv16/tripGO/internal/usecase/trip/saveposition"
)

type Container struct {
	server          *http.Server
	grpcServer      *grpc.Server
	grpcHealth      *grpchealth.Server
	grpcAddr        string
	pool            *pgxpool.Pool
	logger          *slog.Logger
	tracing         *sdktrace.TracerProvider
	metrics         *sdkmetric.MeterProvider
	broker          *kgo.Client
	deadLetters     *kafka.DeadLetterPublisher
	outbox          *outboxPublishing
	stopOutbox      func(context.Context) error
	commands        *commandConsumption
	stopCommands    func(context.Context) error
	positions       *positionPolling
	shutdownTimeout time.Duration
}

func New(ctx context.Context, cfg config.Config) (*Container, error) {
	logger := telemetry.NewLogger(os.Stdout, cfg.LogLevel)
	tracing, err := telemetry.NewTracerProvider(ctx, telemetry.TracingConfig{
		Endpoint:      cfg.OTelEndpoint,
		Protocol:      cfg.OTelProtocol,
		Sampler:       cfg.OTelSampler,
		Ratio:         cfg.OTelSamplerRatio,
		OTLPTimeout:   cfg.OTelOTLPTimeout,
		BatchDelay:    cfg.OTelTraceBatchDelay,
		ExportTimeout: cfg.OTelTraceExportTimeout,
	}, logger)
	if err != nil {
		return nil, err
	}
	metrics, err := telemetry.NewMeterProvider(ctx, telemetry.MetricsConfig{
		Endpoint:      cfg.OTelEndpoint,
		Protocol:      cfg.OTelProtocol,
		OTLPTimeout:   cfg.OTelOTLPTimeout,
		Interval:      cfg.OTelMetricInterval,
		ExportTimeout: cfg.OTelMetricTimeout,
	})
	if err != nil {
		return nil, errors.Join(err, tracing.Shutdown(ctx))
	}
	router := chi.NewRouter()
	metricsMiddleware, err := middleware.Metrics(metrics.Meter("github.com/Pkhmv16/tripGO/internal/http"), router)
	if err != nil {
		return nil, errors.Join(err, tracing.Shutdown(ctx), metrics.Shutdown(ctx))
	}
	router.Use(middleware.Logging(logger), metricsMiddleware)
	pool, err := postgres.NewPostgresPool(ctx,
		postgres.Config{
			URL:             cfg.DatabaseURL,
			MaxConns:        cfg.DatabaseMaxConns,
			MinConns:        cfg.DatabaseMinConns,
			MaxConnLifetime: cfg.DatabaseMaxConnLifetime,
			ConnectTimeout:  cfg.DatabaseConnectTimeout,
		}, tracing, metrics)
	if err != nil {
		return nil, errors.Join(err, tracing.Shutdown(ctx), metrics.Shutdown(ctx))
	}

	tripRepo := triprepository.NewPgTripRepository(pool, cfg.DatabaseQueryTimeout)
	tripMetrics, err := telemetry.NewTripMetrics(ctx, metrics.Meter("github.com/Pkhmv16/tripGO/internal/usecase/trip"), tripRepo)
	if err != nil {
		pool.Close()
		return nil, errors.Join(err, tracing.Shutdown(ctx), metrics.Shutdown(ctx))
	}
	polling, err := newPositionPolling(cfg, tripRepo, logger, tracing, metrics)
	if err != nil {
		shutdownErr := errors.Join(metrics.Shutdown(ctx), tracing.Shutdown(ctx))
		pool.Close()
		return nil, errors.Join(err, shutdownErr)
	}
	app := &Container{
		pool: pool, logger: logger, tracing: tracing, metrics: metrics,
		positions: polling, shutdownTimeout: cfg.ShutdownTimeout, grpcAddr: cfg.GRPCAddr,
	}
	txManager := transaction.NewTxManager(pool,
		cfg.DatabaseRollbackTimeout, cfg.DatabaseQueryTimeout)
	outboxRepo := outbox.New(pool, cfg.DatabaseQueryTimeout)
	if err := app.initKafka(cfg, txManager, outboxRepo); err != nil {
		gatewayErr := polling.push.Close()
		shutdownErr := errors.Join(metrics.Shutdown(ctx), tracing.Shutdown(ctx))
		pool.Close()
		return nil, errors.Join(err, gatewayErr, shutdownErr)
	}

	historyRepo := tripstatushistory.NewPgTripStatusChangeRepository(pool, cfg.DatabaseQueryTimeout)

	idempotencyRepo := tripidempotency.NewPgIdempotencyRepository(pool, cfg.DatabaseQueryTimeout, cfg.IdempotencyTTL)

	tracer := tracing.Tracer("github.com/Pkhmv16/tripGO/internal/usecase/trip")
	commandRepo := processedcommands.New(pool, cfg.DatabaseQueryTimeout)
	createUsecase := createusecase.New(tripRepo, historyRepo, idempotencyRepo, commandRepo, txManager, uuid.Generator{}, logger, tracer, tripMetrics.Created)
	if err := app.initCommands(cfg, createUsecase); err != nil {
		gatewayErr := polling.push.Close()
		app.broker.Close()
		shutdownErr := errors.Join(metrics.Shutdown(ctx), tracing.Shutdown(ctx))
		pool.Close()
		return nil, errors.Join(err, gatewayErr, shutdownErr)
	}
	getUsecase := getusecase.New(tripRepo, logger, tracer)
	finishUsecase := finishusecase.New(tripRepo, historyRepo, txManager, outboxRepo, uuid.Generator{}, logger, tracer, tripMetrics.Completed)
	positionRepo := tripposition.New(pool, cfg.DatabaseQueryTimeout)
	savePositionUsecase := savepositionusecase.New(tripRepo, positionRepo, txManager, polling.queue, logger, tripMetrics.PositionsSaved)
	listPositionsUsecase := listpositionsusecase.New(tripRepo, positionRepo, logger)

	createHandler := create.New(createUsecase, cfg.HTTPMaxBodyBytes, logger)
	getHandler := get.New(getUsecase, logger)
	finishHandler := finish.New(finishUsecase, logger)
	healthHandler := health.New()
	readyHandler := ready.New(pool, cfg.DatabaseQueryTimeout, logger)

	api.HandlerWithOptions(&transport.Handler{
		CreateHandler:        createHandler,
		GetHandler:           getHandler,
		FinishHandler:        finishHandler,
		HealthHandler:        healthHandler,
		ReadyHandler:         readyHandler,
		SavePositionHandler:  saveposition.New(savePositionUsecase, cfg.HTTPMaxBodyBytes),
		ListPositionsHandler: listpositions.New(listPositionsUsecase, logger),
	}, api.ChiServerOptions{
		BaseRouter: router,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			domainerror.WriteInvalidRequest(w, r, "Invalid request parameter")
		},
	})

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           middleware.Recover(logger)(middleware.Tracing(tracing, router)),
		ReadTimeout:       cfg.HTTPReadTimeout,
		ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
		WriteTimeout:      cfg.HTTPWriteTimeout,
		IdleTimeout:       cfg.HTTPIdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	app.server = server
	if err := app.initGRPC(&grpctrip.Server{
		GetHandler: grpcget.New(getUsecase), CreateHandler: grpccreate.New(createUsecase),
		FinishHandler: grpcfinish.New(finishUsecase), AddPositionHandler: grpcaddposition.New(savePositionUsecase),
		ListPositionsHandler: grpclistpositions.New(listPositionsUsecase),
	}); err != nil {
		gatewayErr := polling.push.Close()
		app.broker.Close()
		app.commands.client.Close()
		shutdownErr := errors.Join(metrics.Shutdown(ctx), tracing.Shutdown(ctx))
		pool.Close()
		return nil, errors.Join(err, gatewayErr, shutdownErr)
	}
	return app, nil
}

func (c *Container) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", c.server.Addr)
	if err != nil {
		return errors.Join(fmt.Errorf("listen HTTP: %w", err), c.shutdown(ctx, nil))
	}
	grpcListener, err := net.Listen("tcp", c.grpcAddr)
	if err != nil {
		closeErr := listener.Close()
		return errors.Join(fmt.Errorf("listen gRPC: %w", err), closeErr, c.shutdown(ctx, nil))
	}
	stopPolling := c.positions.start(context.WithoutCancel(ctx))
	c.stopOutbox = c.outbox.start(context.WithoutCancel(ctx))
	c.stopCommands = c.commands.start(context.WithoutCancel(ctx), c.logger)
	c.logger.Info("service started", "address", listener.Addr().String(), "grpc_address", grpcListener.Addr().String())
	serverDone := make(chan error, 2)
	go func() {
		err := c.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		} else if err != nil {
			err = fmt.Errorf("serve HTTP: %w", err)
		}
		serverDone <- err
	}()
	go func() {
		err := c.grpcServer.Serve(grpcListener)
		if errors.Is(err, grpc.ErrServerStopped) {
			err = nil
		} else if err != nil {
			err = fmt.Errorf("serve gRPC: %w", err)
		}
		serverDone <- err
	}()

	var runErr error
	finished := 0
	select {
	case err := <-serverDone:
		runErr = err
		finished = 1
	case <-ctx.Done():
	}
	shutdownErr := c.shutdown(ctx, stopPolling)
	for ; finished < 2; finished++ {
		runErr = errors.Join(runErr, <-serverDone)
	}
	return errors.Join(runErr, shutdownErr)
}

func (c *Container) shutdown(parent context.Context, stopPolling func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), c.shutdownTimeout)
	defer cancel()

	c.logger.InfoContext(ctx, "service stopping")
	outboxDone := make(chan error, 1)
	if c.stopOutbox != nil {
		go func() { outboxDone <- c.stopOutbox(ctx) }()
	} else {
		outboxDone <- nil
	}
	commandsDone := make(chan error, 1)
	if c.stopCommands != nil {
		go func() { commandsDone <- c.stopCommands(ctx) }()
	} else {
		commandsDone <- nil
	}
	shutdownErr := c.shutdownTransports(ctx)
	shutdownErr = errors.Join(shutdownErr, <-commandsDone, <-outboxDone)
	if stopPolling != nil {
		shutdownErr = errors.Join(shutdownErr, stopPolling(ctx))
	}
	shutdownErr = errors.Join(shutdownErr, c.positions.push.Close())
	c.broker.Close()
	shutdownErr = errors.Join(shutdownErr, c.metrics.Shutdown(ctx))
	c.commands.client.Close()
	poolClosed := make(chan struct{})
	go func() {
		c.pool.Close()
		close(poolClosed)
	}()
	select {
	case <-poolClosed:
		shutdownErr = errors.Join(shutdownErr, c.tracing.Shutdown(ctx))
		if shutdownErr == nil {
			c.logger.InfoContext(ctx, "service stopped")
		}
		return shutdownErr
	case <-ctx.Done():
		return errors.Join(shutdownErr, fmt.Errorf("close database pool: %w", ctx.Err()), c.tracing.Shutdown(ctx))
	}
}
