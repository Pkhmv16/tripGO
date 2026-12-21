package push

import (
	"context"
	"errors"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/Pkhmv16/tripGO/internal/infra/retry"
)

type rateLimitError struct {
	error
	delay time.Duration
}

func (e *rateLimitError) Unwrap() error {
	return e.error
}

func IsBreakerFailure(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Internal:
		return true
	default:
		return false
	}
}

func Classify(err error) retry.Decision {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return retry.Decision{Retry: true}
	case codes.ResourceExhausted:
		var limited *rateLimitError
		if errors.As(err, &limited) {
			return retry.Decision{Retry: true, RetryAfter: &limited.delay}
		}
		return retry.Decision{Retry: true}
	default:
		return retry.Decision{Retry: errors.Is(err, context.DeadlineExceeded)}
	}
}

func withRetryAfter(err error, sources ...metadata.MD) error {
	if err == nil || status.Code(err) != codes.ResourceExhausted {
		return err
	}
	for _, md := range sources {
		for _, raw := range md.Get("retry-after") {
			seconds, parseErr := strconv.ParseInt(raw, 10, 32)
			if parseErr == nil && seconds >= 0 {
				return &rateLimitError{error: err, delay: time.Duration(seconds) * time.Second}
			}
		}
	}
	return err
}
