package minio

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	miniolib "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	cfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
)

const (
	defaultHealthInterval = 30 * time.Second
	healthCheckTimeout    = 5 * time.Second
)

type ConnectionOption func(*Connection)

func WithHealthInterval(interval time.Duration) ConnectionOption {
	return func(c *Connection) {
		if interval > 0 {
			c.healthInterval = interval
		}
	}
}

type Connection struct {
	*miniolib.Client

	log            *slog.Logger
	healthInterval time.Duration
}

func NewConnection(config cfg.Config, log *slog.Logger, opts ...ConnectionOption) (*Connection, error) {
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

	conn := &Connection{
		Client:         client,
		log:            log,
		healthInterval: defaultHealthInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(conn)
		}
	}

	return conn, nil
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
	if err := c.check(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}

		return fmt.Errorf("MinIO health check failed: %w", err)
	}

	ticker := time.NewTicker(c.healthInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := c.check(ctx); err != nil && ctx.Err() == nil {
				c.log.Error("MinIO health check failed", "error", err.Error())
			}
		}
	}
}

func (c *Connection) Shutdown(_ context.Context) error {
	return nil
}

func (c *Connection) check(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, healthCheckTimeout)
	defer cancel()

	_, err := c.ListBuckets(checkCtx)

	return err
}
