//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package tripcommands_test
package tripcommands

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

type tripCreator interface {
	CreateTripFromCommand(context.Context, string, model.CreateTripParams) (*trip.Trip, bool, error)
}

type deadLetterPublisher interface {
	Publish(context.Context, *kgo.Record, string, error) error
}

type logger interface {
	ErrorContext(context.Context, string, ...any)
}
