package command

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port"
	chatErrors "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/chat/errors"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
	outboxEntity "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	outboxVO "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
)

type Send struct {
	repo   port.Repository
	outbox port.Outbox
	chats  port.ChatValidator
	tx     port.TxManager
}

func NewSend(
	repo port.Repository,
	outbox port.Outbox,
	chats port.ChatValidator,
	tx port.TxManager,
) *Send {
	return &Send{repo: repo, outbox: outbox, chats: chats, tx: tx}
}

type SendIn struct {
	SenderID       uuid.UUID
	ChatID         uuid.UUID
	Content        string
	IdempotencyKey uuid.UUID
}

type SendOut struct {
	Message entity.Message
}

func (c *Send) Handle(ctx context.Context, in SendIn) (SendOut, error) {
	isMember, err := c.chats.IsMember(ctx, in.ChatID, in.SenderID)
	if err != nil {
		return SendOut{}, err
	}

	if !isMember {
		return SendOut{}, chatErrors.ErrChatAccessDenied
	}

	var saved entity.Message

	if err = c.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		var created bool
		saved, created, err = c.repo.Save(txCtx, entity.Message{
			UserID:         in.SenderID,
			ChatID:         in.ChatID,
			Type:           entity.TypeText,
			Content:        in.Content,
			IdempotencyKey: in.IdempotencyKey,
		})
		if err != nil {
			return err
		}

		if !created {
			return nil
		}

		payload, marshalErr := json.Marshal(saved)
		if marshalErr != nil {
			return fmt.Errorf("marshal outbox payload: %w", marshalErr)
		}

		return c.outbox.Save(txCtx, outboxEntity.Outbox{
			OutboxID:   uuid.New(),
			EntityName: outboxVO.MessageEntity,
			Status:     outboxVO.StatusPending,
			Payload:    payload,
		})
	}); err != nil {
		return SendOut{}, err
	}

	return SendOut{Message: saved}, nil
}
