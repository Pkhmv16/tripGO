package push

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	pushv1 "github.com/Pkhmv16/tripGO/internal/generated/push/v1"
	"github.com/Pkhmv16/tripGO/internal/infra/circuitbreaker"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

type rateLimiter interface {
	Wait(context.Context) error
}

type GRPCGateway struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	timeout time.Duration
	policy  retry.Policy
	limiter rateLimiter
	breaker *circuitbreaker.Breaker
}

func NewGRPC(address string, timeout time.Duration, policy retry.Policy, limiter rateLimiter, breaker *circuitbreaker.Breaker, interceptor grpc.UnaryClientInterceptor) (*GRPCGateway, error) {
	conn, err := grpc.NewClient(address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDisableRetry(),
		grpc.WithUnaryInterceptor(interceptor),
	)
	if err != nil {
		return nil, fmt.Errorf("create push gRPC client: %w", err)
	}
	return &GRPCGateway{conn: conn, client: pushv1.NewPushServiceClient(conn), timeout: timeout, policy: policy, limiter: limiter, breaker: breaker}, nil
}

func (g *GRPCGateway) RequestPosition(ctx context.Context, candidate trip.PositionCandidate) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	request := &pushv1.SendPushRequest{
		RequestId: uuid.NewString(), RecipientId: string(candidate.DriverID),
		Kind: pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data: map[string]string{"trip_id": string(candidate.TripID)},
	}
	policy := g.policy
	policy.CanRetry = func() bool { return g.breaker.State() != circuitbreaker.Open }
	err := policy.Do(ctx, func(ctx context.Context) error {
		return g.breaker.Do(ctx, func(ctx context.Context) error {
			if err := g.limiter.Wait(ctx); err != nil {
				return err
			}
			var header, trailer metadata.MD
			_, err := g.client.SendPush(ctx, request, grpc.Header(&header), grpc.Trailer(&trailer))
			return withRetryAfter(err, header, trailer)
		})
	})
	if err != nil {
		if ctx.Err() != nil {
			err = status.FromContextError(ctx.Err()).Err()
		}
		return fmt.Errorf("request position via gRPC: %w", err)
	}
	return nil
}

func (g *GRPCGateway) Close() error {
	return g.conn.Close()
}
