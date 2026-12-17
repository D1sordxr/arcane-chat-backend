package http

import (
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

type Config struct {
	Port            string
	Timeout         time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

func NewConfig(l *env.Loader) Config {
	return Config{
		Port:            l.String("HTTP_PORT"),
		Timeout:         l.DurationDefault("HTTP_TIMEOUT", 4*time.Second),
		IdleTimeout:     l.DurationDefault("HTTP_IDLE_TIMEOUT", 30*time.Second),
		ShutdownTimeout: l.DurationDefault("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second),
	}
}
