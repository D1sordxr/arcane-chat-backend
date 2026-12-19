package minio

import (
	"context"
	"fmt"
	"time"

	miniolib "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	cfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
)

const healthCheckInterval = 30 * time.Second

type Connection struct {
	*miniolib.Client
}

func NewConnection(config cfg.Config) (*Connection, error) {
	region := config.Region
	if region == "" {
		region = cfg.DefaultRegion
	}

	client, err := miniolib.New(config.Endpoint, &miniolib.Options{
		Creds:  credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""),
		Secure: config.UseSSL,
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}

	return &Connection{Client: client}, nil
}

func NewSigner(config cfg.Config) (*miniolib.Client, error) {
	endpoint := config.PublicEndpoint
	if endpoint == "" {
		endpoint = config.Endpoint
	}

	region := config.Region
	if region == "" {
		region = cfg.DefaultRegion
	}

	client, err := miniolib.New(endpoint, &miniolib.Options{
		Creds:  credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""),
		Secure: config.PublicUseSSL,
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio signer: %w", err)
	}

	return client, nil
}

func (c *Connection) Start(ctx context.Context) error {
	if _, err := c.ListBuckets(ctx); err != nil {
		return fmt.Errorf("MinIO health check failed: %w", err)
	}

	ticker := time.NewTicker(healthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := c.ListBuckets(ctx); err != nil {
				return fmt.Errorf("MinIO health check failed: %w", err)
			}
		}
	}
}

func (c *Connection) Shutdown(_ context.Context) error {
	return nil
}
