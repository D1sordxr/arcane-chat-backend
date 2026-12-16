package wsserver

import (
	"fmt"

	"github.com/D1sordxr/packages/log"
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/logger"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/redis"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

type Config struct {
	Env        apps.AppEnv
	Log        log.Config
	HTTPServer http.Config
	Redis      pkgredis.Config
}

func NewConfig() (*Config, error) {
	l := env.NewLoader()

	cfg := Config{
		Log:        logger.NewConfig(l),
		HTTPServer: http.NewConfig(l),
		Redis:      redis.NewConfig(l),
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

	return &cfg, nil
}
