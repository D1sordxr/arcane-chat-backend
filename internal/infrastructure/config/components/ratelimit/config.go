package ratelimit

import (
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

const (
	DefaultAuthRequests = 10
	DefaultAuthWindow   = time.Minute
)

type Config struct {
	Requests   int
	Window     time.Duration
	TrustProxy bool
}

func (c Config) Enabled() bool {
	return c.Requests > 0 && c.Window > 0
}

func NewAuthConfig(l *env.Loader) Config {
	return Config{
		Requests:   l.IntDefault("AUTH_RATE_LIMIT_REQUESTS", DefaultAuthRequests),
		Window:     l.DurationDefault("AUTH_RATE_LIMIT_WINDOW", DefaultAuthWindow),
		TrustProxy: l.BoolDefault("AUTH_RATE_LIMIT_TRUST_PROXY", false),
	}
}
