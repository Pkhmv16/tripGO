package kafka

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

type Publisher struct {
	client  producer
	timeout time.Duration
	policy  retry.Policy
}

func NewPublisher(client producer, timeout time.Duration, policy retry.Policy) *Publisher {
	return &Publisher{client: client, timeout: timeout, policy: policy}
}

func (p *Publisher) publish(ctx context.Context, record kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	return p.policy.Do(ctx, func(ctx context.Context) error {
		attempt := record
		return p.client.ProduceSync(ctx, &attempt).FirstErr()
	})
}

func Classify(err error) retry.Decision {
	var networkErr net.Error
	transient := kerr.IsRetriable(err) ||
		errors.Is(err, kgo.ErrRecordTimeout) || errors.Is(err, kgo.ErrRecordRetries) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) || errors.As(err, &networkErr) && networkErr.Timeout()
	return retry.Decision{Retry: transient}
}
