package wsserver_test

import (
	"slices"
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/wsserver"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/redis"
)

func setRequiredWSEnv(t *testing.T) {
	t.Helper()

	t.Setenv("APP_ENV", "local")
	t.Setenv("HTTP_PORT", "8081")
	t.Setenv("REDIS_ADDRESS", "localhost:6379")
	t.Setenv("JWT_SECRET_KEY", "secret")
	t.Setenv("API_GRPC_ADDRESS", "localhost:9090")
}

func TestNewConfigDefaults(t *testing.T) {
	setRequiredWSEnv(t)

	cfg, err := wsserver.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig() err = %v", err)
	}

	if cfg.APIAddress != "localhost:9090" {
		t.Errorf("APIAddress = %q, want localhost:9090", cfg.APIAddress)
	}
	if cfg.Stream.Name != redis.DefaultStream {
		t.Errorf("Stream.Name = %q, want %q", cfg.Stream.Name, redis.DefaultStream)
	}
	if cfg.Cookie.Name != "jwt" {
		t.Errorf("Cookie.Name = %q, want jwt", cfg.Cookie.Name)
	}
	if !slices.Equal(cfg.AllowedOrigins, []string{"http://localhost:3000"}) {
		t.Errorf("AllowedOrigins = %v, want [http://localhost:3000]", cfg.AllowedOrigins)
	}
	if cfg.GRPCTimeout != 5*time.Second {
		t.Errorf("GRPCTimeout = %v, want 5s", cfg.GRPCTimeout)
	}
	if cfg.StreamBlock != 5*time.Second {
		t.Errorf("StreamBlock = %v, want 5s", cfg.StreamBlock)
	}
}

func TestNewConfigRejectsNonPositiveTimeouts(t *testing.T) {
	for _, key := range []string{"WS_GRPC_TIMEOUT", "REDIS_STREAM_BLOCK"} {
		t.Run(key, func(t *testing.T) {
			setRequiredWSEnv(t)
			t.Setenv(key, "0s")

			if _, err := wsserver.NewConfig(); err == nil {
				t.Fatalf("NewConfig() with %s=0s returned nil error", key)
			}
		})
	}
}
