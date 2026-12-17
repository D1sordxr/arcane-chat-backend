package outbox

import "github.com/google/uuid"

type EntityName string

const (
	EntityMessage         EntityName = "message"
	EntityChatMemberAdded EntityName = "chat_member_added"
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusProcessed Status = "processed"
	StatusFailed    Status = "failed"
)

type Outbox struct {
	OutboxID   uuid.UUID
	EntityName EntityName
	Status     Status
	Payload    []byte
}
