package port

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/vo"
	outboxEntity "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
)

//go:generate mockgen -source=port.go -destination=mocks/port_mocks.go -package=mocks

type Repository interface {
	Save(ctx context.Context, message entity.Message) (entity.Message, bool, error)
}

type VoiceRepository interface {
	SaveVoice(ctx context.Context, data vo.SaveVoiceData) (entity.Message, bool, error)
}

type Outbox interface {
	Save(ctx context.Context, outbox outboxEntity.Outbox) error
}

type Reader interface {
	List(ctx context.Context, filter vo.ReadFilter) ([]entity.MessageForPreview, error)
}

type UploadService interface {
	PresignedPut(ctx context.Context, objectKey string) (string, time.Time, error)
}

type ChatValidator interface {
	IsMember(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (bool, error)
}

type TxManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
