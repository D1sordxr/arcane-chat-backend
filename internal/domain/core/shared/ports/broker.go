package ports

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/broker/entity"
)

type Producer interface {
	Publish(ctx context.Context, message entity.Message) error
}
