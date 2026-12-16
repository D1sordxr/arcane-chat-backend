package ports

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
)

type Repository interface {
	Save(ctx context.Context, outbox entity.Outbox) error
}
