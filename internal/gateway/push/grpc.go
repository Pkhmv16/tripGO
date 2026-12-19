package push

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	pushv1 "github.com/Pkhmv16/tripGO/internal/generated/push/v1"
)

type GRPCGateway struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	timeout time.Duration
}

func NewGRPC(address string, timeout time.Duration, interceptor grpc.UnaryClientInterceptor) (*GRPCGateway, error) {
	conn, err := grpc.NewClient(address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDisableRetry(),
		grpc.WithUnaryInterceptor(interceptor),
	)
	if err != nil {
		return nil, fmt.Errorf("create push gRPC client: %w", err)
	}
	return &GRPCGateway{conn: conn, client: pushv1.NewPushServiceClient(conn), timeout: timeout}, nil
}

func (g *GRPCGateway) RequestPosition(ctx context.Context, candidate trip.PositionCandidate) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	_, err := g.client.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId: uuid.NewString(), RecipientId: string(candidate.DriverID),
		Kind: pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data: map[string]string{"trip_id": string(candidate.TripID)},
	})
	if err != nil {
		return fmt.Errorf("request position via gRPC: %w", err)
	}
	return nil
}

func (g *GRPCGateway) Close() error {
	return g.conn.Close()
}
