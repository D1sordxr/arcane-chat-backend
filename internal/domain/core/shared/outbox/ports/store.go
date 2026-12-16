package ports

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/filters"
)

type ProcessStore interface {
	GetMessagesForUpdate(ctx context.Context, outbox filters.GetOutbox) ([]entity.Outbox, error)
	UpdateStatus(ctx context.Context, status filters.SetOutboxStatus) error
}
