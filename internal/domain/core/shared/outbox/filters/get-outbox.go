package filters

import "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"

type GetOutbox struct {
	EntityName vo.EntityName
	Status     vo.OutboxStatus
	Limit      int
}
