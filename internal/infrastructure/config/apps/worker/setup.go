package worker

import (
	"fmt"

	"awesome-chat/internal/infrastructure/config/components/postgres"
	"awesome-chat/internal/infrastructure/config/components/redis"
	"awesome-chat/internal/infrastructure/config/loader"
)

const defaultConfigPath = "./configs/worker/prod.yaml"

type Config struct {
	Storage          postgres.Config `yaml:"storage"`
	StreamSubscriber redis.Config    `yaml:"stream_subscriber"`
}

func NewConfig() (*Config, error) {
	var cfg Config
	if err := loader.Read(defaultConfigPath, &cfg); err != nil {
		return nil, fmt.Errorf("worker config: %w", err)
	}
	return &cfg, nil
}
