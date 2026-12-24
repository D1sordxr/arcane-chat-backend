package api_test

import (
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/api"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/ratelimit"
)

func setRequiredAPIEnv(t *testing.T) {
	t.Helper()

	t.Setenv("APP_ENV", "local")
	t.Setenv("POSTGRES_HOST", "localhost")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "arcane")
	t.Setenv("POSTGRES_USER", "postgres")
	t.Setenv("POSTGRES_PASSWORD", "secret")
	t.Setenv("MINIO_ENDPOINT", "localhost:9000")
	t.Setenv("MINIO_ACCESS_KEY", "access")
	t.Setenv("MINIO_SECRET_KEY", "secret")
	t.Setenv("JWT_SECRET_KEY", "jwt-secret")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("GRPC_PORT", "9090")
}

func TestNewConfigAuthRateLimitDefaults(t *testing.T) {
	setRequiredAPIEnv(t)

	cfg, err := api.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig() err = %v, want nil", err)
	}

	if cfg.AuthRateLimit.Requests != ratelimit.DefaultAuthRequests {
		t.Errorf("Requests = %d, want %d", cfg.AuthRateLimit.Requests, ratelimit.DefaultAuthRequests)
	}
	if cfg.AuthRateLimit.Window != ratelimit.DefaultAuthWindow {
		t.Errorf("Window = %v, want %v", cfg.AuthRateLimit.Window, ratelimit.DefaultAuthWindow)
	}
	if cfg.AuthRateLimit.TrustProxy {
		t.Error("TrustProxy = true, want false")
	}
	if !cfg.AuthRateLimit.Enabled() {
		t.Error("Enabled() = false, want true")
	}
}

func TestNewConfigAllowsDisablingAuthRateLimit(t *testing.T) {
	setRequiredAPIEnv(t)
	t.Setenv("AUTH_RATE_LIMIT_REQUESTS", "0")

	cfg, err := api.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig() err = %v, want nil", err)
	}
	if cfg.AuthRateLimit.Enabled() {
		t.Error("Enabled() = true, want false when requests=0")
	}
}

func TestNewConfigRejectsInvalidAuthRateLimit(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{name: "negative_requests", key: "AUTH_RATE_LIMIT_REQUESTS", val: "-1"},
		{name: "zero_window", key: "AUTH_RATE_LIMIT_WINDOW", val: "0s"},
		{name: "negative_window", key: "AUTH_RATE_LIMIT_WINDOW", val: "-1m"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredAPIEnv(t)
			t.Setenv(tc.key, tc.val)

			if _, err := api.NewConfig(); err == nil {
				t.Fatalf("NewConfig() with %s=%s returned nil error", tc.key, tc.val)
			}
		})
	}
}

func TestNewConfigRejectsNonPositiveCookieTTL(t *testing.T) {
	for _, value := range []string{"0s", "-1h"} {
		t.Run(value, func(t *testing.T) {
			setRequiredAPIEnv(t)
			t.Setenv("AUTH_COOKIE_TTL", value)

			if _, err := api.NewConfig(); err == nil {
				t.Fatalf("NewConfig() with AUTH_COOKIE_TTL=%s returned nil error", value)
			}
		})
	}
}

func TestNewConfigParsesCustomAuthRateLimit(t *testing.T) {
	setRequiredAPIEnv(t)
	t.Setenv("AUTH_RATE_LIMIT_REQUESTS", "25")
	t.Setenv("AUTH_RATE_LIMIT_WINDOW", "2m")
	t.Setenv("AUTH_RATE_LIMIT_TRUST_PROXY", "true")

	cfg, err := api.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig() err = %v, want nil", err)
	}

	if cfg.AuthRateLimit.Requests != 25 {
		t.Errorf("Requests = %d, want 25", cfg.AuthRateLimit.Requests)
	}
	if cfg.AuthRateLimit.Window != 2*time.Minute {
		t.Errorf("Window = %v, want 2m", cfg.AuthRateLimit.Window)
	}
	if !cfg.AuthRateLimit.TrustProxy {
		t.Error("TrustProxy = false, want true")
	}
}
