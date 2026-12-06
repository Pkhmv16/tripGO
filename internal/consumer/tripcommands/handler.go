package tripcommands

import (
	"context"
	"errors"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
)

type Handler struct {
	creator  tripCreator
	dlq      deadLetterPublisher
	logger   logger
	tracer   trace.Tracer
	consumed metric.Int64Counter
}

func New(creator tripCreator, dlq deadLetterPublisher, log logger, tracer trace.Tracer, meter metric.Meter) (*Handler, error) {
	consumed, err := meter.Int64Counter("tripgo.commands.consumed")
	if err != nil {
		return nil, err
	}
	return &Handler{creator: creator, dlq: dlq, logger: log, tracer: tracer, consumed: consumed}, nil
}

func (h *Handler) Handle(ctx context.Context, record *kgo.Record) (err error) {
	carrier := propagation.MapCarrier{}
	for _, header := range record.Headers {
		carrier.Set(header.Key, string(header.Value))
	}
	ctx = propagation.TraceContext{}.Extract(ctx, carrier)
	ctx, span := h.tracer.Start(ctx, "consume", trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attribute.String("messaging.destination.name", record.Topic)))
	defer span.End()
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "command handling failed")
		}
	}()
	id, params, processingErr := decode(record.Value)
	reason := "invalid_request"
	created := false
	if processingErr == nil {
		_, created, processingErr = h.creator.CreateTripFromCommand(ctx, id, params)
		reason = "processing_error"
		var validationErr *trip.ValidationError
		if errors.As(processingErr, &validationErr) {
			reason = "invalid_request"
		}
		if errors.Is(processingErr, trip.ErrDriverBusy) {
			reason = "driver_busy"
		}
	}
	result := "duplicate"
	if created {
		result = "ok"
	}
	if processingErr != nil {
		h.logger.ErrorContext(ctx, "command processing failed", "topic", record.Topic, "partition", record.Partition, "offset", record.Offset, "reason", reason, "error", processingErr)
		if err := h.dlq.Publish(ctx, record, reason, processingErr); err != nil {
			return err
		}
		result = "dlq"
	}
	h.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	return nil
}
