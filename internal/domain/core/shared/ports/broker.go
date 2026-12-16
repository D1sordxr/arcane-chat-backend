package ports

import (
	"context"

	"awesome-chat/internal/domain/core/shared/broker/entity"
)

type Producer interface {
	Publish(ctx context.Context, message entity.Message) error
}
