package outboxprocessor

import (
	"fmt"

	"github.com/D1sordxr/packages/log"
	pkgpostgres "github.com/D1sordxr/packages/postgres"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/kafka"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/logger"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

type Config struct {
	Env           apps.AppEnv
	Log           log.Config
	Storage       pkgpostgres.Config
	MessageBroker kafka.Config
}

func NewConfig() (*Config, error) {
	l := env.NewLoader()

	cfg := Config{
		Log:           logger.NewConfig(l),
		Storage:       postgres.NewConfig(l),
		MessageBroker: kafka.NewConfig(l),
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

	return &cfg, nil
}
