//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package addposition_test
package addposition

import (
	"context"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

type usecaseContract interface {
	SavePosition(context.Context, trip.Position) (trip.Position, error)
}
