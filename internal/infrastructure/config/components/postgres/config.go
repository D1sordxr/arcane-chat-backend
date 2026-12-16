package postgres

import (
	pkgpostgres "github.com/D1sordxr/packages/postgres"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

func NewConfig(l *env.Loader) pkgpostgres.Config {
	return pkgpostgres.Config{
		Host:     l.String("POSTGRES_HOST"),
		Port:     l.Int("POSTGRES_PORT"),
		Database: l.String("POSTGRES_DB"),
		User:     l.String("POSTGRES_USER"),
		Password: l.String("POSTGRES_PASSWORD"),
		SSLMode:  l.StringDefault("POSTGRES_SSL_MODE", ""),
	}
}
