package push

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	pushv1 "github.com/Pkhmv16/tripGO/internal/generated/push/v1"
	"github.com/Pkhmv16/tripGO/internal/infra/circuitbreaker"
	"github.com/Pkhmv16/tripGO/internal/infra/ratelimit"
	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

type limitedClient struct {
	ids        []string
	retryAfter string
}

type recoveringClient struct {
	calls int
}

func (c *recoveringClient) SendPush(context.Context, *pushv1.SendPushRequest, ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
	c.calls++
	if c.calls <= 2 {
		return nil, status.Error(codes.Unavailable, "unavailable")
	}
	return &pushv1.SendPushResponse{}, nil
}

func TestBreakerStopsRetriesAndSkipsLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &recoveringClient{}
		limiter, err := ratelimit.NewBucket(1, 2, "push.send", metricnoop.Int64Counter{})
		if err != nil {
			t.Fatal(err)
		}
		breaker, err := circuitbreaker.New(2, time.Second, 1, circuitbreaker.Options{IsFailure: IsBreakerFailure})
		if err != nil {
			t.Fatal(err)
		}
		backoff, err := retry.NewBackoff(time.Millisecond, time.Second, 2, 0)
		if err != nil {
			t.Fatal(err)
		}
		gateway := GRPCGateway{
			client: client, timeout: 2 * time.Second, limiter: limiter, breaker: breaker,
			policy: retry.Policy{Backoff: backoff, MaxAttempts: 3, Classify: Classify},
		}
		request := func() error { return gateway.RequestPosition(t.Context(), trip.PositionCandidate{}) }
		start := time.Now()
		if err := request(); status.Code(err) != codes.Unavailable || client.calls != 2 || time.Since(start) != time.Millisecond {
			t.Fatalf("unexpected retry: err=%v calls=%d elapsed=%v", err, client.calls, time.Since(start))
		}
		start = time.Now()
		if err := request(); !errors.Is(err, circuitbreaker.ErrOpen) || client.calls != 2 || time.Since(start) != 0 {
			t.Fatalf("expected immediate rejection: err=%v calls=%d elapsed=%v", err, client.calls, time.Since(start))
		}
		time.Sleep(time.Second)
		if err := request(); err != nil || client.calls != 3 || breaker.State() != circuitbreaker.Closed {
			t.Fatalf("failed recovery: err=%v calls=%d state=%s", err, client.calls, breaker.State())
		}
	})
}

func (c *limitedClient) SendPush(_ context.Context, req *pushv1.SendPushRequest, opts ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
	c.ids = append(c.ids, req.RequestId)
	if len(c.ids) > 1 {
		return &pushv1.SendPushResponse{}, nil
	}
	for _, opt := range opts {
		if trailer, ok := opt.(grpc.TrailerCallOption); ok {
			*trailer.TrailerAddr = metadata.Pairs("retry-after", c.retryAfter)
		}
	}
	return nil, status.Error(codes.ResourceExhausted, "rate limited")
}

func TestPushRetryAfter(t *testing.T) {
	for _, tt := range []struct {
		name       string
		retryAfter string
		timeout    time.Duration
		elapsed    time.Duration
		code       codes.Code
		calls      int
	}{
		{"recovered", "2", 3 * time.Second, 2 * time.Second, codes.OK, 2},
		{"budget exhausted", "2", time.Second, time.Second, codes.DeadlineExceeded, 1},
		{"retry waits for token", "0", 2 * time.Second, time.Second, codes.OK, 2},
		{"deadline before token", "0", time.Millisecond, time.Millisecond, codes.DeadlineExceeded, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				backoff, err := retry.NewBackoff(time.Millisecond, time.Second, 2, 0)
				if err != nil {
					t.Fatal(err)
				}
				client := &limitedClient{retryAfter: tt.retryAfter}
				limiter, err := ratelimit.NewBucket(1, 1, "push.send", metricnoop.Int64Counter{})
				if err != nil {
					t.Fatal(err)
				}
				breaker, err := circuitbreaker.New(1, time.Minute, 1, circuitbreaker.Options{IsFailure: IsBreakerFailure})
				if err != nil {
					t.Fatal(err)
				}
				gateway := GRPCGateway{
					breaker: breaker,
					client:  client, timeout: tt.timeout, limiter: limiter,
					policy: retry.Policy{Backoff: backoff, MaxAttempts: 3, Classify: Classify},
				}
				start := time.Now()
				err = gateway.RequestPosition(t.Context(), trip.PositionCandidate{})
				if status.Code(err) != tt.code || len(client.ids) != tt.calls || time.Since(start) != tt.elapsed {
					t.Fatalf("got %v, %d calls, elapsed %v", err, len(client.ids), time.Since(start))
				}
				for _, id := range client.ids {
					if id == "" || id != client.ids[0] {
						t.Fatalf("inconsistent request IDs: %v", client.ids)
					}
				}
			})
		})
	}
}
