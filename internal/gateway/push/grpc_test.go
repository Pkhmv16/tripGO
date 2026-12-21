package push_test

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/gateway/push"
	pushv1 "github.com/Pkhmv16/tripGO/internal/generated/push/v1"
	"github.com/Pkhmv16/tripGO/internal/infra/circuitbreaker"
	"github.com/Pkhmv16/tripGO/internal/infra/ratelimit"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

type pushServer struct {
	pushv1.UnimplementedPushServiceServer
	send func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
}

func (s *pushServer) SendPush(ctx context.Context, request *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	return s.send(ctx, request)
}

func TestGRPCRequestPositionSendsCommand(t *testing.T) {
	candidate := trip.PositionCandidate{TripID: "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111", DriverID: "8860b315-ec86-42eb-a17c-7c163d721ff5"}
	requests := make(chan string, 2)
	gateway := newGRPCGateway(t, func(_ context.Context, request *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		if _, err := uuid.Parse(request.RequestId); err != nil {
			t.Errorf("request_id = %q, want UUID", request.RequestId)
		}
		if request.RecipientId != string(candidate.DriverID) || request.Kind != pushv1.PushKind_PUSH_KIND_REQUEST_POSITION ||
			len(request.Data) != 1 || request.Data["trip_id"] != string(candidate.TripID) || request.Title != "" || request.Body != "" {
			t.Errorf("unexpected push payload: %v", request)
		}
		requests <- request.RequestId
		return &pushv1.SendPushResponse{}, nil
	}, time.Second)
	for range 2 {
		if err := gateway.RequestPosition(t.Context(), candidate); err != nil {
			t.Fatal(err)
		}
	}
	if first, second := <-requests, <-requests; first == second {
		t.Fatal("independent commands reused request_id")
	}
}

func TestGRPCRequestPositionPreservesGRPCStatus(t *testing.T) {
	for code, want := range map[codes.Code]int32{
		codes.Unavailable: 3, codes.DeadlineExceeded: 3, codes.ResourceExhausted: 3,
		codes.InvalidArgument: 1, codes.Canceled: 1, codes.PermissionDenied: 1,
	} {
		t.Run(code.String(), func(t *testing.T) {
			var attempts atomic.Int32
			gateway := newGRPCGateway(t, func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				attempts.Add(1)
				return nil, status.Error(code, "stub failure")
			}, time.Second)
			if err := gateway.RequestPosition(t.Context(), trip.PositionCandidate{}); status.Code(err) != code {
				t.Fatalf("error = %v, want %s", err, code)
			}
			if got := attempts.Load(); got != want {
				t.Fatalf("attempts = %d, want %d", got, want)
			}
		})
	}
}

func TestGRPCRequestPositionUsesClientTimeout(t *testing.T) {
	gateway := newGRPCGateway(t, func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}, 50*time.Millisecond)
	if err := gateway.RequestPosition(t.Context(), trip.PositionCandidate{}); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
}

func newGRPCGateway(t *testing.T, handler func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error), timeout time.Duration) *push.GRPCGateway {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pushv1.RegisterPushServiceServer(server, &pushServer{send: handler})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-done; err != nil {
			t.Errorf("serve gRPC: %v", err)
		}
	})
	backoff, err := retry.NewBackoff(time.Nanosecond, time.Nanosecond, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	policy := retry.Policy{Backoff: backoff, MaxAttempts: 3, Classify: push.Classify}
	limiter, err := ratelimit.NewBucket(20, 40, "push.send", metricnoop.Int64Counter{})
	if err != nil {
		t.Fatal(err)
	}
	breaker, err := circuitbreaker.New(3, time.Second, 2, circuitbreaker.Options{IsFailure: push.IsBreakerFailure})
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := push.NewGRPC(listener.Addr().String(), timeout, policy, limiter, breaker, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := gateway.Close(); err != nil {
			t.Error(err)
		}
	})
	return gateway
}
