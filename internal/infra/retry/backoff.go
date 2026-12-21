package retry

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math"
	"time"
)

type Backoff struct {
	initial    time.Duration
	maxDelay   time.Duration
	multiplier float64
	jitter     float64
}

func NewBackoff(initial, maxDelay time.Duration, multiplier, jitter float64) (Backoff, error) {
	switch {
	case initial <= 0 || maxDelay < initial:
		return Backoff{}, errors.New("backoff requires 0 < initial <= max delay")
	case multiplier < 1 || math.IsNaN(multiplier) || math.IsInf(multiplier, 1):
		return Backoff{}, errors.New("backoff multiplier must be finite and at least 1")
	case jitter < 0 || jitter > 1 || math.IsNaN(jitter):
		return Backoff{}, errors.New("backoff jitter must be between 0 and 1")
	}
	return Backoff{initial: initial, maxDelay: maxDelay, multiplier: multiplier, jitter: jitter}, nil
}

func (b Backoff) Delay(attempt int) time.Duration {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return b.delay(attempt, float64(binary.BigEndian.Uint32(buf[:]))/math.MaxUint32)
}

func (b Backoff) delay(attempt int, sample float64) time.Duration {
	base := float64(b.initial) * math.Pow(b.multiplier, float64(max(0, attempt)))
	delay := min(base, float64(b.maxDelay)) * (1 + b.jitter*(2*sample-1))
	if delay >= float64(b.maxDelay) {
		return b.maxDelay
	}
	return time.Duration(math.Round(delay))
}
