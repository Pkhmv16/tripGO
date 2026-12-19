//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package kafka_test
package kafka

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
)

type producer interface {
	ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults
}

type commandHandler interface {
	Handle(context.Context, *kgo.Record) error
}

type consumerClient interface {
	PollRecords(context.Context, int) kgo.Fetches
	CommitRecords(context.Context, ...*kgo.Record) error
	PauseFetchPartitions(map[string][]int32) map[string][]int32
	ResumeFetchPartitions(map[string][]int32)
	SetOffsets(map[string]map[int32]kgo.EpochOffset)
	AllowRebalance()
}
