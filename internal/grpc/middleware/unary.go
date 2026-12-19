package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func Unary(logger *slog.Logger, tracer trace.Tracer, meter metric.Meter) (grpc.UnaryServerInterceptor, error) {
	duration, err := meter.Float64Histogram("rpc.server.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create RPC duration metric: %w", err)
	}
	return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
		md, _ := metadata.FromIncomingContext(ctx)
		ctx = propagation.TraceContext{}.Extract(ctx, metadataCarrier(md))
		ctx, span := tracer.Start(ctx, info.FullMethod, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("rpc.method", info.FullMethod), attribute.String("rpc.system", "grpc")))
		defer span.End()
		started := time.Now()
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.ErrorContext(ctx, "gRPC handler panic", "method", info.FullMethod,
					"panic", recovered, "stack", string(debug.Stack()))
				response = nil
				err = status.Error(codes.Internal, "internal server error")
			}
			code := status.Code(err)
			elapsed := time.Since(started)
			attrs := []attribute.KeyValue{
				attribute.String("rpc.method", info.FullMethod),
				attribute.Int("rpc.grpc.status_code", int(code)),
			}
			duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attrs...))
			span.SetAttributes(attrs...)
			level := slog.LevelInfo
			if err != nil {
				span.RecordError(err)
				span.SetStatus(otelcodes.Error, code.String())
			}
			if code == codes.Internal || code == codes.Unknown {
				level = slog.LevelError
			}
			logger.Log(ctx, level, "RPC handled", "method", info.FullMethod,
				"status", code.String(), "duration_ms", float64(elapsed)/float64(time.Millisecond))
		}()
		return handler(ctx, request)
	}, nil
}

type metadataCarrier metadata.MD

func (m metadataCarrier) Get(key string) string {
	values := metadata.MD(m).Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (m metadataCarrier) Set(key, value string) {
	metadata.MD(m).Set(key, value)
}

func (m metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}
