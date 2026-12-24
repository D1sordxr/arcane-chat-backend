package api

import (
	"errors"
	"fmt"

	"github.com/D1sordxr/packages/log"
	pkgpostgres "github.com/D1sordxr/packages/postgres"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/cookie"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/grpcserver"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/jwt"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/logger"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/ratelimit"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

type Config struct {
	Env           apps.AppEnv
	Log           log.Config
	Storage       pkgpostgres.Config
	MinIO         minio.Config
	HTTPServer    http.Config
	GRPCServer    grpcserver.Config
	Cookie        cookie.Config
	JWT           jwt.Config
	AuthRateLimit ratelimit.Config

	AllowedOrigins []string
}

func NewConfig() (*Config, error) {
	l := env.NewLoader()

	cfg := Config{
		Log:           logger.NewConfig(l),
		Storage:       postgres.NewConfig(l),
		MinIO:         minio.NewConfig(l),
		HTTPServer:    http.NewConfig(l),
		GRPCServer:    grpcserver.NewConfig(l),
		Cookie:        cookie.NewConfig(l),
		JWT:           jwt.NewConfig(l),
		AuthRateLimit: ratelimit.NewAuthConfig(l),

		AllowedOrigins: l.StringSliceDefault("HTTP_ALLOWED_ORIGINS", ",", []string{"http://localhost:3000"}),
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
		return nil, fmt.Errorf("api config: %w", err)
	}

	if cfg.Cookie.TTL <= 0 {
		return nil, errors.New("api config: AUTH_COOKIE_TTL must be positive")
	}
	if cfg.AuthRateLimit.Requests < 0 {
		return nil, errors.New("api config: AUTH_RATE_LIMIT_REQUESTS must be non-negative")
	}
	if cfg.AuthRateLimit.Requests > 0 && cfg.AuthRateLimit.Window <= 0 {
		return nil, errors.New("api config: AUTH_RATE_LIMIT_WINDOW must be positive")
	}

	return &cfg, nil
}
