package ports

import (
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"

	"github.com/google/uuid"
)

type EntityCreator interface {
	Do(
		outboxID uuid.UUID,
		entityName vo.EntityName,
		payload []byte,
	) entity.Outbox
}
