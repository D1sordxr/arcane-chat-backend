package entity

import (
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"

	"github.com/google/uuid"
)

type Outbox struct {
	OutboxID   uuid.UUID
	EntityName vo.EntityName
	Status     vo.OutboxStatus
	Payload    []byte
}
