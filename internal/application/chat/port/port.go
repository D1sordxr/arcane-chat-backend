package port

import (
	"context"

	"github.com/google/uuid"

	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

//go:generate mockgen -source=port.go -destination=mocks/port_mocks.go -package=mocks

type Repository interface {
	Create(ctx context.Context, chatID uuid.UUID, name string) error
	AddMembers(ctx context.Context, chatID uuid.UUID, memberIDs []uuid.UUID) error
	AddMember(ctx context.Context, chatID uuid.UUID, memberID uuid.UUID) error
}

type Outbox interface {
	Save(ctx context.Context, outbox domainOutbox.Outbox) error
}

type Validator interface {
	IsMember(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (bool, error)
}

type PreviewReader interface {
	Previews(ctx context.Context, userID uuid.UUID) ([]domainChat.Preview, error)
	BatchParticipants(ctx context.Context, chatIDs []uuid.UUID) (map[uuid.UUID][]domainChat.Participant, error)
}

type UserValidator interface {
	ValidateByID(ctx context.Context, userID uuid.UUID) error
	ValidateMultiple(ctx context.Context, userIDs []uuid.UUID) error
}

type TxManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
