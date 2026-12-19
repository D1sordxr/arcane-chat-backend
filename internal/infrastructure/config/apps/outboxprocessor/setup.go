package outboxprocessor

import (
	"errors"
	"fmt"
	"time"

	"github.com/D1sordxr/packages/log"
	pkgpostgres "github.com/D1sordxr/packages/postgres"
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/logger"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/redis"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

const (
	defaultBatchSize        = 100
	defaultPollInterval     = 200 * time.Millisecond
	defaultBatchTimeout     = 10 * time.Second
	defaultCleanupRetention = 24 * time.Hour
	defaultCleanupInterval  = time.Hour
	defaultCleanupBatchSize = 1000
)

type Config struct {
	Env              apps.AppEnv
	Log              log.Config
	Storage          pkgpostgres.Config
	Redis            pkgredis.Config
	Stream           redis.StreamConfig
	BatchSize        int
	PollInterval     time.Duration
	BatchTimeout     time.Duration
	CleanupRetention time.Duration
	CleanupInterval  time.Duration
	CleanupBatchSize int
}

func NewConfig() (*Config, error) {
	l := env.NewLoader()

	cfg := Config{
		Log:              logger.NewConfig(l),
		Storage:          postgres.NewConfig(l),
		Redis:            redis.NewConfig(l),
		Stream:           redis.NewStreamConfig(l),
		BatchSize:        l.IntDefault("OUTBOX_BATCH_SIZE", defaultBatchSize),
		PollInterval:     l.DurationDefault("OUTBOX_POLL_INTERVAL", defaultPollInterval),
		BatchTimeout:     l.DurationDefault("OUTBOX_BATCH_TIMEOUT", defaultBatchTimeout),
		CleanupRetention: l.DurationDefault("OUTBOX_CLEANUP_RETENTION", defaultCleanupRetention),
		CleanupInterval:  l.DurationDefault("OUTBOX_CLEANUP_INTERVAL", defaultCleanupInterval),
		CleanupBatchSize: l.IntDefault("OUTBOX_CLEANUP_BATCH_SIZE", defaultCleanupBatchSize),
	}

	l.Custom("APP_ENV", func(raw string) error {
		appEnv, err := apps.ParseAppEnv(raw)
		if err != nil {
			return err
		}
		cfg.Env = appEnv

		return nil
	})

	if err := l.Err(); err != nil {
		return nil, fmt.Errorf("outbox-processor config: %w", err)
	}

	if cfg.Stream.MaxLen <= 0 {
		return nil, errors.New("outbox-processor config: REDIS_STREAM_MAX_LEN must be positive")
	}
	if cfg.BatchSize <= 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_BATCH_SIZE must be positive")
	}
	if cfg.PollInterval <= 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_POLL_INTERVAL must be positive")
	}
	if cfg.BatchTimeout <= 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_BATCH_TIMEOUT must be positive")
	}
	if cfg.CleanupRetention < 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_CLEANUP_RETENTION must be non-negative")
	}
	if cfg.CleanupRetention > 0 && cfg.CleanupInterval <= 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_CLEANUP_INTERVAL must be positive")
	}
	if cfg.CleanupRetention > 0 && cfg.CleanupBatchSize <= 0 {
		return nil, errors.New("outbox-processor config: OUTBOX_CLEANUP_BATCH_SIZE must be positive")
	}

	return &cfg, nil
}
