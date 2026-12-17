package command

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/chat/port"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/chat/entity"
	chatErrors "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/chat/errors"
	outboxEntity "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	outboxVO "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
)

type AddMember struct {
	repo   port.Repository
	chats  port.Validator
	users  port.UserValidator
	outbox port.Outbox
	tx     port.TxManager
}

func NewAddMember(
	repo port.Repository,
	chats port.Validator,
	users port.UserValidator,
	outbox port.Outbox,
	tx port.TxManager,
) *AddMember {
	return &AddMember{
		repo:   repo,
		chats:  chats,
		users:  users,
		outbox: outbox,
		tx:     tx,
	}
}

type AddMemberIn struct {
	CallerID uuid.UUID
	ChatID   uuid.UUID
	UserID   uuid.UUID
}

type AddMemberOut struct{}

func (c *AddMember) Handle(ctx context.Context, in AddMemberIn) (AddMemberOut, error) {
	callerIsMember, err := c.chats.IsMember(ctx, in.ChatID, in.CallerID)
	if err != nil {
		return AddMemberOut{}, err
	}

	if !callerIsMember {
		return AddMemberOut{}, chatErrors.ErrChatAccessDenied
	}

	if err = c.users.ValidateByID(ctx, in.UserID); err != nil {
		return AddMemberOut{}, err
	}

	alreadyMember, err := c.chats.IsMember(ctx, in.ChatID, in.UserID)
	if err != nil {
		return AddMemberOut{}, err
	}

	if alreadyMember {
		return AddMemberOut{}, chatErrors.ErrChatMemberExists
	}

	payload, err := json.Marshal(entity.MemberAddedEvent{
		ChatID: in.ChatID,
		UserID: in.UserID,
	})
	if err != nil {
		return AddMemberOut{}, fmt.Errorf("marshal chat member added payload: %w", err)
	}

	if err = c.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if addErr := c.repo.AddMember(txCtx, in.ChatID, in.UserID); addErr != nil {
			return addErr
		}

		return c.outbox.Save(txCtx, outboxEntity.Outbox{
			OutboxID:   uuid.New(),
			EntityName: outboxVO.ChatMemberAddedEntity,
			Status:     outboxVO.StatusPending,
			Payload:    payload,
		})
	}); err != nil {
		return AddMemberOut{}, err
	}

	return AddMemberOut{}, nil
}
