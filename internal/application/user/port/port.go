package port

import (
	"context"

	"github.com/google/uuid"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

//go:generate mockgen -source=port.go -destination=mocks/port_mocks.go -package=mocks

type Repository interface {
	Save(ctx context.Context, user domainUser.User) error
}

type Provider interface {
	ByEmail(ctx context.Context, email string) (domainUser.User, error)
}

type Reader interface {
	ByID(ctx context.Context, userID uuid.UUID) (domainUser.User, error)
	Search(ctx context.Context, filter domainUser.SearchFilter) ([]domainUser.Summary, error)
}

type ChatIDsReader interface {
	ChatIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

type TokenCreator interface {
	Do(user domainUser.User) (string, error)
}
