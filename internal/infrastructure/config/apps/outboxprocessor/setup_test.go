package outboxprocessor_test

import (
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/outboxprocessor"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/redis"
)

func setRequiredOutboxEnv(t *testing.T) {
	t.Helper()

	t.Setenv("APP_ENV", "local")
	t.Setenv("POSTGRES_HOST", "localhost")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "arcane")
	t.Setenv("POSTGRES_USER", "postgres")
	t.Setenv("POSTGRES_PASSWORD", "secret")
	t.Setenv("REDIS_ADDRESS", "localhost:6379")
}

func TestNewConfigDefaults(t *testing.T) {
	setRequiredOutboxEnv(t)

	cfg, err := outboxprocessor.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig() err = %v, want nil", err)
	}

	if cfg.Stream.Name != redis.DefaultStream {
		t.Errorf("Stream.Name = %q, want %q", cfg.Stream.Name, redis.DefaultStream)
	}
	if cfg.Stream.MaxLen != redis.DefaultStreamMaxLen {
		t.Errorf("Stream.MaxLen = %d, want %d", cfg.Stream.MaxLen, redis.DefaultStreamMaxLen)
	}
	if cfg.BatchSize != 100 {
		t.Errorf("BatchSize = %d, want 100", cfg.BatchSize)
	}
	if cfg.PollInterval != 200*time.Millisecond {
		t.Errorf("PollInterval = %v, want 200ms", cfg.PollInterval)
	}
	if cfg.BatchTimeout != 10*time.Second {
		t.Errorf("BatchTimeout = %v, want 10s", cfg.BatchTimeout)
	}
}

func TestNewConfigRejectsNonPositiveSettings(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{name: "max_len", key: "REDIS_STREAM_MAX_LEN", val: "0"},
		{name: "batch_size", key: "OUTBOX_BATCH_SIZE", val: "-1"},
		{name: "poll_interval", key: "OUTBOX_POLL_INTERVAL", val: "0s"},
		{name: "batch_timeout", key: "OUTBOX_BATCH_TIMEOUT", val: "-5s"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredOutboxEnv(t)
			t.Setenv(tc.key, tc.val)

			if _, err := outboxprocessor.NewConfig(); err == nil {
				t.Fatalf("NewConfig() with %s=%s returned nil error", tc.key, tc.val)
			}
		})
	}
}
