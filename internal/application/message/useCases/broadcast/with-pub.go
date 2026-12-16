package broadcast

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/dto"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/vo"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/ports"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/ports/ws"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type MessageBroadcastWithPubImpl struct {
	log *slog.Logger
	pub ports.StreamPublisher
	br  ws.MessageBroadcaster
}

func NewMessageBroadcastWithPubImpl(
	log *slog.Logger,
	pub ports.StreamPublisher,
	br ws.MessageBroadcaster,
) *MessageBroadcastWithPubImpl {
	return &MessageBroadcastWithPubImpl{
		log: log,
		pub: pub,
		br:  br,
	}
}

func (m *MessageBroadcastWithPubImpl) Execute(
	ctx context.Context,
	req dto.BroadcastWithPubRequest,
) error {
	const op = "MessageBroadcastWithPub.Execute"
	withFields := func(fields ...any) []any {
		return append([]any{
			"operation", op,
		}, fields...)
	}
	m.log.Info("Starting operation", withFields()...)

	timestamp := time.Now().UTC()

	if err := m.pub.Publish(ctx, vo.StreamMessage{
		Event:     vo.SentMessageEvent,
		UserID:    req.UserID,
		ChatID:    req.ChatID,
		Content:   req.Content,
		Timestamp: timestamp,
	}.ToMap()); err != nil {
		m.log.Error("Failed to publish message.",
			withFields("error", err.Error())...)
		return fmt.Errorf("%s: %w", op, err)
	}

	if err := m.br.Broadcast(ctx, chathub.Message{ // TODO: prefer to replace into domain
		UserID:    req.UserID,
		ChatID:    req.ChatID,
		Content:   req.Content,
		Timestamp: timestamp.Format(time.RFC3339Nano),
	}); err != nil {
		m.log.Error("Failed to broadcast message. Message will be saved to DB.",
			withFields("error", err.Error())...)
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}
