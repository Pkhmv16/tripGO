//go:build integration

package trip_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	domaintrip "github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
	triprepository "github.com/Pkhmv16/tripGO/internal/repository/postgres/trip"
	"github.com/Pkhmv16/tripGO/internal/repository/postgres/tripposition"
	testpostgres "github.com/Pkhmv16/tripGO/internal/testutil/postgres"
)

func TestListPositionsOrdersByRecordedAtThenID(t *testing.T) {
	pool := testpostgres.NewPool(t)
	const timeout = 3 * time.Second
	trips := triprepository.NewPgTripRepository(pool, timeout)
	positions := tripposition.New(pool, timeout)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Second)
	ride := domaintrip.NewTrip(domaintrip.TripId(uuid.NewString()), domaintrip.UserId(uuid.NewString()),
		domaintrip.DriverId(uuid.NewString()), 0, 0, 1, 1, 100, now.Add(-time.Hour))
	if err := trips.Create(ctx, ride); err != nil {
		t.Fatal(err)
	}

	recordedTimes := []time.Time{now, now.Add(-time.Minute), now.Add(-time.Minute)}
	inserted := make([]int64, 0, len(recordedTimes))
	for _, recordedAt := range recordedTimes {
		point, err := positions.Save(ctx, domaintrip.Position{TripID: ride.Id, RecordedAt: recordedAt})
		if err != nil {
			t.Fatal(err)
		}
		inserted = append(inserted, point.ID)
	}

	points, err := positions.ListByTrip(ctx, ride.Id)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(points))
	for _, point := range points {
		ids = append(ids, point.ID)
	}
	want := []int64{inserted[1], inserted[2], inserted[0]}
	if !slices.Equal(ids, want) {
		t.Errorf("position IDs = %v, want %v", ids, want)
	}
	tests := []struct {
		name   string
		filter model.PositionFilter
		want   []int64
	}{
		{name: "from inclusive", filter: model.PositionFilter{From: &now}, want: []int64{inserted[0]}},
		{name: "to inclusive", filter: model.PositionFilter{To: &recordedTimes[1]}, want: []int64{inserted[1], inserted[2]}},
		{name: "exact time", filter: model.PositionFilter{From: &recordedTimes[1], To: &recordedTimes[1]}, want: []int64{inserted[1], inserted[2]}},
		{name: "limit preserves tie order", filter: model.PositionFilter{Limit: 1}, want: []int64{inserted[1]}},
		{name: "filter before limit", filter: model.PositionFilter{From: &now, Limit: 1}, want: []int64{inserted[0]}},
		{name: "empty range", filter: model.PositionFilter{From: new(now.Add(time.Second))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := positions.ListByTripFiltered(ctx, ride.Id, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			gotIDs := make([]int64, 0, len(got))
			for _, point := range got {
				gotIDs = append(gotIDs, point.ID)
			}
			if !slices.Equal(gotIDs, tt.want) {
				t.Fatalf("position IDs = %v, want %v", gotIDs, tt.want)
			}
		})
	}
}
