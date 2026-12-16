package redis

import (
	pkgredis "github.com/D1sordxr/packages/redis"

	"awesome-chat/internal/infrastructure/config/env"
)

func NewConfig(l *env.Loader) pkgredis.Config {
	return pkgredis.Config{
		Addr:     l.String("REDIS_ADDRESS"),
		Password: l.StringDefault("REDIS_PASSWORD", ""),
	}
}
