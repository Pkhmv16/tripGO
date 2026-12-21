package config

import (
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type RetryConfig struct {
	MaxAttempts int
	Initial     time.Duration
	Max         time.Duration
	Multiplier  float64
	Jitter      float64
}

type Config struct {
	BrokerBrokers          []string
	TripEventsTopic        string
	TripCommandsTopic      string
	TripCommandsDLQTopic   string
	ConsumerGroup          string
	ConsumerWorkers        int
	ConsumerPollErrorDelay time.Duration
	ConsumerLagTimeout     time.Duration
	BrokerPublishTimeout   time.Duration
	BrokerRetry            RetryConfig
	OutboxPollInterval     time.Duration
	OutboxBatchSize        int
	PositionCheckInterval  time.Duration
	PositionStaleAfter     time.Duration
	PositionWorkers        int
	PositionQueueSize      int
	PositionBatchSize      int
	PushGRPCAddr           string
	PushRequestTimeout     time.Duration
	PushRateLimitRPS       int
	PushRateLimitBurst     int
	PushBreakerFailures    int
	PushBreakerOpenFor     time.Duration
	PushBreakerSuccesses   int
	PushRetry              RetryConfig
	OTelEndpoint           string
	OTelProtocol           string
	OTelSampler            string
	OTelSamplerRatio       float64
	OTelOTLPTimeout        time.Duration
	OTelTraceBatchDelay    time.Duration
	OTelTraceExportTimeout time.Duration
	OTelMetricInterval     time.Duration
	OTelMetricTimeout      time.Duration
	HTTPAddr               string
	GRPCAddr               string
	HTTPReadTimeout        time.Duration
	HTTPReadHeaderTimeout  time.Duration
	HTTPWriteTimeout       time.Duration
	HTTPIdleTimeout        time.Duration
	HTTPMaxBodyBytes       int64

	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	DatabaseURL             string
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	DatabaseMaxConnLifetime time.Duration
	DatabaseConnectTimeout  time.Duration
	DatabaseQueryTimeout    time.Duration
	DatabaseRollbackTimeout time.Duration
	IdempotencyTTL          time.Duration
}

func LoadConfig() (Config, error) {
	var cfg Config

	cfg.HTTPAddr = strings.TrimSpace(os.Getenv("HTTP_ADDR"))
	if cfg.HTTPAddr == "" {
		return Config{}, fmt.Errorf("HTTP_ADDR is required")
	}

	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return Config{}, fmt.Errorf("invalid HTTP_ADDR: %w", err)
	}

	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, fmt.Errorf("HTTP_ADDR must contain a port between 1 and 65535")
	}

	cfg.DatabaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	cfg.HTTPMaxBodyBytes, err = readPositiveInt64("HTTP_MAX_BODY_BYTES")
	if err != nil {
		return Config{}, err
	}

	level := strings.TrimSpace(os.Getenv("LOG_LEVEL"))
	switch level {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error")
	}

	cfg.DatabaseMaxConns, err = readInt32("DATABASE_MAX_CONNS")
	if err != nil {
		return Config{}, err
	}

	cfg.DatabaseMinConns, err = readInt32("DATABASE_MIN_CONNS")
	if err != nil {
		return Config{}, err
	}

	if cfg.DatabaseMaxConns <= 0 {
		return Config{}, fmt.Errorf("DATABASE_MAX_CONNS must be positive")
	}

	if cfg.DatabaseMinConns < 0 || cfg.DatabaseMinConns > cfg.DatabaseMaxConns {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS must be between 0 and DATABASE_MAX_CONNS")
	}

	durations := []struct {
		name   string
		target *time.Duration
	}{
		{"HTTP_READ_TIMEOUT", &cfg.HTTPReadTimeout},
		{"HTTP_READ_HEADER_TIMEOUT", &cfg.HTTPReadHeaderTimeout},
		{"HTTP_WRITE_TIMEOUT", &cfg.HTTPWriteTimeout},
		{"HTTP_IDLE_TIMEOUT", &cfg.HTTPIdleTimeout},
		{"SHUTDOWN_TIMEOUT", &cfg.ShutdownTimeout},
		{"DATABASE_MAX_CONN_LIFETIME", &cfg.DatabaseMaxConnLifetime},
		{"DATABASE_CONNECT_TIMEOUT", &cfg.DatabaseConnectTimeout},
		{"DATABASE_QUERY_TIMEOUT", &cfg.DatabaseQueryTimeout},
		{"DATABASE_ROLLBACK_TIMEOUT", &cfg.DatabaseRollbackTimeout},
		{"IDEMPOTENCY_TTL", &cfg.IdempotencyTTL},
	}

	for _, settings := range durations {
		value, err := readPositiveDuration(settings.name, 0)
		if err != nil {
			return Config{}, err
		}

		*settings.target = value
	}

	if cfg.IdempotencyTTL < time.Microsecond {
		return Config{}, fmt.Errorf(
			"IDEMPOTENCY_TTL must be at least 1 microsecond",
		)
	}

	if err := cfg.loadTelemetry(); err != nil {
		return Config{}, err
	}
	if err := cfg.loadPositionPolling(); err != nil {
		return Config{}, err
	}
	if err := cfg.loadKafka(); err != nil {
		return Config{}, err
	}
	cfg.GRPCAddr = strings.TrimSpace(os.Getenv("GRPC_ADDR"))
	if cfg.GRPCAddr == "" {
		cfg.GRPCAddr = ":9091"
	}
	_, grpcPort, err := net.SplitHostPort(cfg.GRPCAddr)
	if err != nil {
		return Config{}, fmt.Errorf("invalid GRPC_ADDR: %w", err)
	}
	grpcPortNumber, err := strconv.Atoi(grpcPort)
	if err != nil || grpcPortNumber < 1 || grpcPortNumber > 65535 {
		return Config{}, fmt.Errorf("GRPC_ADDR must contain a port between 1 and 65535")
	}
	return cfg, nil
}

func (cfg *Config) loadKafka() error {
	raw := strings.TrimSpace(os.Getenv("BROKER_BROKERS"))
	if raw == "" {
		return fmt.Errorf("BROKER_BROKERS is required")
	}
	for _, broker := range strings.Split(raw, ",") {
		broker = strings.TrimSpace(broker)
		if broker == "" {
			return fmt.Errorf("BROKER_BROKERS must contain non-empty addresses")
		}
		cfg.BrokerBrokers = append(cfg.BrokerBrokers, broker)
	}
	cfg.TripEventsTopic = strings.TrimSpace(os.Getenv("TRIP_EVENTS_TOPIC"))
	if cfg.TripEventsTopic == "" {
		cfg.TripEventsTopic = "trip.events.v1"
	}
	var err error
	cfg.TripCommandsTopic = strings.TrimSpace(os.Getenv("TRIP_COMMANDS_TOPIC"))
	if cfg.TripCommandsTopic == "" {
		cfg.TripCommandsTopic = "trip.commands.v1"
	}
	cfg.TripCommandsDLQTopic = strings.TrimSpace(os.Getenv("TRIP_COMMANDS_DLQ_TOPIC"))
	if cfg.TripCommandsDLQTopic == "" {
		cfg.TripCommandsDLQTopic = "trip.commands.v1.dlq"
	}
	cfg.ConsumerGroup = strings.TrimSpace(os.Getenv("CONSUMER_GROUP"))
	if cfg.ConsumerGroup == "" {
		cfg.ConsumerGroup = "trip-service"
	}
	cfg.ConsumerWorkers, err = readPositiveInt("CONSUMER_WORKERS", 4)
	if err != nil {
		return err
	}
	cfg.ConsumerPollErrorDelay, err = readPositiveDuration("CONSUMER_POLL_ERROR_DELAY", time.Second)
	if err != nil {
		return err
	}
	cfg.ConsumerLagTimeout, err = readPositiveDuration("CONSUMER_LAG_TIMEOUT", 2*time.Second)
	if err != nil {
		return err
	}
	cfg.BrokerPublishTimeout, err = readPositiveDuration("BROKER_PUBLISH_TIMEOUT", 3*time.Second)
	if err != nil {
		return err
	}
	cfg.OutboxPollInterval, err = readPositiveDuration("OUTBOX_POLL_INTERVAL", time.Second)
	if err != nil {
		return err
	}
	cfg.OutboxBatchSize, err = readPositiveInt("OUTBOX_BATCH_SIZE", 100)
	if err != nil {
		return err
	}
	return cfg.BrokerRetry.load("BROKER")
}

func (cfg *Config) loadPositionPolling() error {
	var err error
	cfg.PositionCheckInterval, err = readPositiveDuration("POSITION_CHECK_INTERVAL", 30*time.Second)
	if err != nil {
		return err
	}
	cfg.PositionStaleAfter, err = readPositiveDuration("POSITION_STALE_AFTER", time.Minute)
	if err != nil {
		return err
	}
	cfg.PositionWorkers, err = readPositiveInt("POSITION_WORKERS", 4)
	if err != nil {
		return err
	}
	cfg.PositionQueueSize, err = readPositiveInt("POSITION_QUEUE_SIZE", 100)
	if err != nil {
		return err
	}
	cfg.PositionBatchSize, err = readPositiveInt("POSITION_BATCH_SIZE", 100)
	if err != nil {
		return err
	}
	cfg.PushGRPCAddr = strings.TrimSpace(os.Getenv("PUSH_GRPC_ADDR"))
	if cfg.PushGRPCAddr == "" {
		return fmt.Errorf("PUSH_GRPC_ADDR is required")
	}
	cfg.PushRequestTimeout, err = readPositiveDuration("PUSH_REQUEST_TIMEOUT", time.Second)
	if err != nil {
		return err
	}
	cfg.PushRateLimitRPS, err = readPositiveInt("PUSH_RATE_LIMIT_RPS", 20)
	if err != nil {
		return err
	}
	cfg.PushRateLimitBurst, err = readPositiveInt("PUSH_RATE_LIMIT_BURST", 40)
	if err != nil {
		return err
	}
	cfg.PushBreakerFailures, err = readPositiveInt("PUSH_BREAKER_FAILURES", 3)
	if err != nil {
		return err
	}
	cfg.PushBreakerOpenFor, err = readPositiveDuration("PUSH_BREAKER_OPEN_DURATION", 10*time.Second)
	if err != nil {
		return err
	}
	cfg.PushBreakerSuccesses, err = readPositiveInt("PUSH_BREAKER_SUCCESSES", 2)
	if err != nil {
		return err
	}
	return cfg.PushRetry.load("PUSH")
}

func (cfg *RetryConfig) load(prefix string) error {
	var err error
	cfg.MaxAttempts, err = readPositiveInt(prefix+"_RETRY_MAX_ATTEMPTS", 3)
	if err != nil {
		return err
	}
	cfg.Initial, err = readPositiveDuration(prefix+"_BACKOFF_INITIAL", 100*time.Millisecond)
	if err != nil {
		return err
	}
	cfg.Max, err = readPositiveDuration(prefix+"_BACKOFF_MAX", 2*time.Second)
	if err != nil {
		return err
	}
	if cfg.Max < cfg.Initial {
		return fmt.Errorf("%[1]s_BACKOFF_MAX must be at least %[1]s_BACKOFF_INITIAL", prefix)
	}
	cfg.Multiplier, err = readFloatInRange(prefix+"_BACKOFF_MULTIPLIER", 2, 1, math.MaxFloat64)
	if err != nil {
		return err
	}
	cfg.Jitter, err = readFloatInRange(prefix+"_BACKOFF_JITTER", 0.2, 0, 1)
	return err
}

func readFloatInRange(name string, fallback, low, high float64) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || value < low || value > high {
		return 0, fmt.Errorf("%s must be between %g and %g", name, low, high)
	}
	return value, nil
}

func readPositiveInt(name string, defaultValue int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return defaultValue, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return value, nil
}

func readInt32(name string) (int32, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, fmt.Errorf("%s is required", name)
	}

	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid int32: %w", name, err)
	}

	return int32(value), nil
}

func readPositiveDuration(name string, defaultValue time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		if defaultValue > 0 {
			return defaultValue, nil
		}
		return 0, fmt.Errorf("%s is required", name)
	}

	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration: %w", name, err)
	}

	if value <= 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}

	return value, nil
}

func readPositiveInt64(name string) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid int64: %w", name, err)
	}

	if value <= 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}

	return value, nil
}

func (cfg *Config) loadTelemetry() error {
	cfg.OTelEndpoint = strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	endpoint, err := url.Parse(cfg.OTelEndpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must be an HTTP or HTTPS URL")
	}
	cfg.OTelProtocol = strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL"))
	if cfg.OTelProtocol != "grpc" && cfg.OTelProtocol != "http/protobuf" {
		return fmt.Errorf("OTEL_EXPORTER_OTLP_PROTOCOL must be grpc or http/protobuf")
	}
	cfg.OTelSampler = strings.TrimSpace(os.Getenv("OTEL_TRACES_SAMPLER"))
	if cfg.OTelSampler == "" {
		cfg.OTelSampler = "parentbased_always_on"
	}
	cfg.OTelSamplerRatio = 1
	if raw := strings.TrimSpace(os.Getenv("OTEL_TRACES_SAMPLER_ARG")); raw != "" {
		cfg.OTelSamplerRatio, err = strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(cfg.OTelSamplerRatio) || cfg.OTelSamplerRatio < 0 || cfg.OTelSamplerRatio > 1 {
			return fmt.Errorf("OTEL_TRACES_SAMPLER_ARG must be between 0 and 1")
		}
	}
	durations := []struct {
		name         string
		target       *time.Duration
		defaultValue time.Duration
	}{
		{"OTEL_EXPORTER_OTLP_TIMEOUT", &cfg.OTelOTLPTimeout, 2 * time.Second},
		{"OTEL_BSP_SCHEDULE_DELAY", &cfg.OTelTraceBatchDelay, time.Second},
		{"OTEL_BSP_EXPORT_TIMEOUT", &cfg.OTelTraceExportTimeout, 2 * time.Second},
		{"OTEL_METRIC_EXPORT_INTERVAL", &cfg.OTelMetricInterval, 5 * time.Second},
		{"OTEL_METRIC_EXPORT_TIMEOUT", &cfg.OTelMetricTimeout, 2 * time.Second},
	}
	for _, setting := range durations {
		value, err := readMilliseconds(setting.name, setting.defaultValue)
		if err != nil {
			return err
		}
		*setting.target = value
	}
	return nil
}

func readMilliseconds(name string, defaultValue time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return defaultValue, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 || value > math.MaxInt64/int64(time.Millisecond) {
		return 0, fmt.Errorf("%s must be a positive duration in whole milliseconds", name)
	}
	return time.Duration(value) * time.Millisecond, nil
}
