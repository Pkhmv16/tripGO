package container

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	grpcmiddleware "github.com/Pkhmv16/tripGO/internal/grpc/middleware"
	grpctrip "github.com/Pkhmv16/tripGO/internal/grpc/trip"
)

func (c *Container) initGRPC(service *grpctrip.Server) error {
	const scope = "github.com/Pkhmv16/tripGO/internal/grpc"
	interceptor, err := grpcmiddleware.Unary(c.logger, c.tracing.Tracer(scope), c.metrics.Meter(scope))
	if err != nil {
		return err
	}
	c.grpcServer = grpc.NewServer(grpc.UnaryInterceptor(interceptor))
	tripv1.RegisterTripServiceServer(c.grpcServer, service)
	c.grpcHealth = health.NewServer()
	c.grpcHealth.SetServingStatus("", healthv1.HealthCheckResponse_SERVING)
	c.grpcHealth.SetServingStatus("tripgo.trip.v1.TripService", healthv1.HealthCheckResponse_SERVING)
	healthv1.RegisterHealthServer(c.grpcServer, c.grpcHealth)
	reflection.Register(c.grpcServer)
	return nil
}

func (c *Container) shutdownTransports(ctx context.Context) error {
	c.grpcHealth.Shutdown()
	stopped := make(chan struct{})
	go func() {
		c.grpcServer.GracefulStop()
		close(stopped)
	}()
	stopAtDeadline := context.AfterFunc(ctx, c.grpcServer.Stop)
	defer stopAtDeadline()

	var shutdownErr error
	if err := c.server.Shutdown(ctx); err != nil {
		shutdownErr = fmt.Errorf("shutdown HTTP: %w", err)
		if err := c.server.Close(); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("close HTTP: %w", err))
		}
	}
	<-stopped
	if ctx.Err() != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown transports: %w", ctx.Err()))
	}
	return shutdownErr
}
