package ports

import (
	"context"
)

type StreamPublisher interface {
	Publish(ctx context.Context, data map[string]any) error
}
