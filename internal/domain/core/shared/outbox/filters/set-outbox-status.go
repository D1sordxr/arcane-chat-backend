package filters

import (
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"

	"github.com/google/uuid"
)

type SetOutboxStatus struct {
	OutboxID uuid.UUID
	Status   vo.OutboxStatus
}
