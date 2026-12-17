package command

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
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
	Message domainMessage.Message
}

func (c *Send) Handle(ctx context.Context, in SendIn) (SendOut, error) {
	isMember, err := c.chats.IsMember(ctx, in.ChatID, in.SenderID)
	if err != nil {
		return SendOut{}, err
	}

	if !isMember {
		return SendOut{}, domainChat.ErrAccessDenied
	}

	var saved domainMessage.Message

	if err = c.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		var created bool
		saved, created, err = c.repo.Save(txCtx, domainMessage.Message{
			UserID:         in.SenderID,
			ChatID:         in.ChatID,
			Type:           domainMessage.TypeText,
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

		return c.outbox.Save(txCtx, domainOutbox.Outbox{
			OutboxID:   uuid.New(),
			EntityName: domainOutbox.EntityMessage,
			Status:     domainOutbox.StatusPending,
			Payload:    payload,
		})
	}); err != nil {
		return SendOut{}, err
	}

	return SendOut{Message: saved}, nil
}
