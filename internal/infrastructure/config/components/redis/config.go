package redis

import (
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"
)

const (
	DefaultStream       = "chat:events"
	DefaultStreamMaxLen = 10000
)

type StreamConfig struct {
	Name   string
	MaxLen int64
}

func NewConfig(l *env.Loader) pkgredis.Config {
	return pkgredis.Config{
		Addr:     l.String("REDIS_ADDRESS"),
		Password: l.StringDefault("REDIS_PASSWORD", ""),
	}
}

func NewStreamConfig(l *env.Loader) StreamConfig {
	return StreamConfig{
		Name:   l.StringDefault("REDIS_STREAM", DefaultStream),
		MaxLen: l.Int64Default("REDIS_STREAM_MAX_LEN", DefaultStreamMaxLen),
	}
}
