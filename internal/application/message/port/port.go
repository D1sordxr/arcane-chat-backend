package port

import (
	"context"
	"time"

	"github.com/google/uuid"

	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

//go:generate mockgen -source=port.go -destination=mocks/port_mocks.go -package=mocks

type Repository interface {
	Save(ctx context.Context, message domainMessage.Message) (domainMessage.Message, bool, error)
}

type VoiceRepository interface {
	SaveVoice(ctx context.Context, data domainMessage.SaveVoiceData) (domainMessage.Message, bool, error)
}

type Outbox interface {
	Save(ctx context.Context, outbox domainOutbox.Outbox) error
}

type Reader interface {
	List(ctx context.Context, filter domainMessage.ReadFilter) ([]domainMessage.Preview, error)
}

type UploadService interface {
	PresignedPut(ctx context.Context, objectKey, contentType string, sizeBytes int64) (string, time.Time, error)
}

type ChatValidator interface {
	IsMember(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (bool, error)
}

type TxManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
