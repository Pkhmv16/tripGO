package tripcommands_test

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Pkhmv16/tripGO/internal/consumer/tripcommands"
	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

const validCommand = `{"command_id":"3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73","user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c","driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5","start_point":{"latitude":59.9398,"longitude":30.3146},"end_point":{"latitude":59.929,"longitude":30.3626},"price":1450,"issued_at":"2026-08-24T12:00:00Z","future_field":true}`

type fixture struct {
	creator *MocktripCreator
	dlq     *MockdeadLetterPublisher
	log     *Mocklogger
	record  *kgo.Record
}

func (f *fixture) create(created bool, err error) {
	f.creator.EXPECT().CreateTripFromCommand(gomock.Any(), "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73", gomock.Any()).DoAndReturn(
		func(_ context.Context, _ string, params model.CreateTripParams) (*trip.Trip, bool, error) {
			if params.Price != 1450 || params.StartLatitude != 59.9398 || string(params.DriverId) != "8860b315-ec86-42eb-a17c-7c163d721ff5" {
				panic("incorrect command conversion")
			}
			return &trip.Trip{}, created, err
		})
}

func (f *fixture) deadLetter(reason string, err error) {
	f.log.EXPECT().ErrorContext(gomock.Any(), "command processing failed", "topic", f.record.Topic, "partition", f.record.Partition, "offset", f.record.Offset, "reason", reason, "error", gomock.Any())
	f.dlq.EXPECT().Publish(gomock.Any(), f.record, reason, gomock.Any()).Return(err)
}

func TestHandle(t *testing.T) {
	databaseErr := errors.New("database unavailable")
	publishErr := errors.New("DLQ unavailable")
	tests := []struct {
		name, payload string
		setup         func(*fixture)
		wantErr       error
	}{
		{name: "created", payload: validCommand, setup: func(f *fixture) { f.create(true, nil) }},
		{name: "duplicate", payload: validCommand, setup: func(f *fixture) { f.create(false, nil) }},
		{name: "busy driver", payload: validCommand, setup: func(f *fixture) { f.create(false, trip.ErrDriverBusy); f.deadLetter("driver_busy", nil) }},
		{name: "database error", payload: validCommand, setup: func(f *fixture) { f.create(false, databaseErr); f.deadLetter("processing_error", nil) }},
		{name: "validation error", payload: validCommand, setup: func(f *fixture) {
			f.create(false, &trip.ValidationError{Field: "price", Reason: "invalid"})
			f.deadLetter("invalid_request", nil)
		}},
		{name: "invalid JSON", payload: `{`, setup: func(f *fixture) { f.deadLetter("invalid_request", nil) }},
		{name: "missing fields", payload: `{"price":0}`, setup: func(f *fixture) { f.deadLetter("invalid_request", nil) }},
		{name: "null", payload: `null`, setup: func(f *fixture) { f.deadLetter("invalid_request", nil) }},
		{name: "DLQ publish error", payload: `{`, setup: func(f *fixture) { f.deadLetter("invalid_request", publishErr) }, wantErr: publishErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			f := &fixture{creator: NewMocktripCreator(ctrl), dlq: NewMockdeadLetterPublisher(ctrl), log: NewMocklogger(ctrl), record: &kgo.Record{Topic: "trip.commands.v1", Partition: 2, Offset: 10, Value: []byte(tt.payload)}}
			tt.setup(f)
			handler, err := tripcommands.New(f.creator, f.dlq, f.log, tracenoop.NewTracerProvider().Tracer("test"), metricnoop.NewMeterProvider().Meter("test"))
			if err != nil {
				t.Fatal(err)
			}
			if err := handler.Handle(t.Context(), f.record); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Handle = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
