package jwt

import "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"

type Config struct {
	SecretKey string
}

func NewConfig(l *env.Loader) Config {
	return Config{
		SecretKey: l.String("JWT_SECRET_KEY"),
	}
}
