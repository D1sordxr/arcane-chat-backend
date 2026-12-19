package minio

import "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/env"

const DefaultRegion = "us-east-1"

type Config struct {
	Endpoint       string
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	Region         string
	UseSSL         bool
	PublicUseSSL   bool
}

func NewConfig(l *env.Loader) Config {
	endpoint := l.String("MINIO_ENDPOINT")
	useSSL := l.BoolDefault("MINIO_USE_SSL", false)

	return Config{
		Endpoint:       endpoint,
		PublicEndpoint: l.StringDefault("MINIO_PUBLIC_ENDPOINT", endpoint),
		AccessKey:      l.String("MINIO_ACCESS_KEY"),
		SecretKey:      l.String("MINIO_SECRET_KEY"),
		Region:         l.StringDefault("MINIO_REGION", DefaultRegion),
		UseSSL:         useSSL,
		PublicUseSSL:   l.BoolDefault("MINIO_PUBLIC_USE_SSL", useSSL),
	}
}
