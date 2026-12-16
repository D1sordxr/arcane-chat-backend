package redis

import (
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

func NewConfig(l *env.Loader) pkgredis.Config {
	return pkgredis.Config{
		Addr:     l.String("REDIS_ADDRESS"),
		Password: l.StringDefault("REDIS_PASSWORD", ""),
	}
}
