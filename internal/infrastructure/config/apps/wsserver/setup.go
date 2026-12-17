package wsserver

import (
	"errors"
	"fmt"
	"time"

	"github.com/D1sordxr/packages/log"
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/cookie"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/jwt"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/logger"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/redis"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

const (
	defaultGRPCTimeout = 5 * time.Second
	defaultStreamBlock = 5 * time.Second
)

type Config struct {
	Env            apps.AppEnv
	Log            log.Config
	HTTPServer     http.Config
	Redis          pkgredis.Config
	Stream         redis.StreamConfig
	JWT            jwt.Config
	Cookie         cookie.Config
	APIAddress     string
	AllowedOrigins []string
	GRPCTimeout    time.Duration
	StreamBlock    time.Duration
}

func NewConfig() (*Config, error) {
	l := env.NewLoader()

	cfg := Config{
		Log:            logger.NewConfig(l),
		HTTPServer:     http.NewConfig(l),
		Redis:          redis.NewConfig(l),
		Stream:         redis.NewStreamConfig(l),
		JWT:            jwt.NewConfig(l),
		Cookie:         cookie.NewConfig(l),
		APIAddress:     l.String("API_GRPC_ADDRESS"),
		AllowedOrigins: l.StringSliceDefault("HTTP_ALLOWED_ORIGINS", ",", []string{"http://localhost:3000"}),
		GRPCTimeout:    l.DurationDefault("WS_GRPC_TIMEOUT", defaultGRPCTimeout),
		StreamBlock:    l.DurationDefault("REDIS_STREAM_BLOCK", defaultStreamBlock),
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
		return nil, fmt.Errorf("ws-server config: %w", err)
	}

	if cfg.GRPCTimeout <= 0 {
		return nil, errors.New("ws-server config: WS_GRPC_TIMEOUT must be positive")
	}
	if cfg.StreamBlock <= 0 {
		return nil, errors.New("ws-server config: REDIS_STREAM_BLOCK must be positive")
	}

	return &cfg, nil
}
