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

type Create struct {
	repo   port.Repository
	users  port.UserValidator
	reader port.PreviewReader
	outbox port.Outbox
	tx     port.TxManager
}

func NewCreate(
	repo port.Repository,
	users port.UserValidator,
	reader port.PreviewReader,
	outbox port.Outbox,
	tx port.TxManager,
) *Create {
	return &Create{repo: repo, users: users, reader: reader, outbox: outbox, tx: tx}
}

type CreateIn struct {
	OwnerID   uuid.UUID
	Name      string
	MemberIDs []string
}

type CreateOut struct {
	ChatID       uuid.UUID
	Name         string
	Participants []entity.Participant
}

func (c *Create) Handle(ctx context.Context, in CreateIn) (CreateOut, error) {
	if in.Name == "" {
		return CreateOut{}, chatErrors.ErrChatShortName
	}

	members, err := c.members(in)
	if err != nil {
		return CreateOut{}, err
	}

	if err = c.users.ValidateMultiple(ctx, members); err != nil {
		return CreateOut{}, err
	}

	chatID := uuid.New()
	var participants []entity.Participant

	if err = c.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if createErr := c.repo.Create(txCtx, chatID, in.Name); createErr != nil {
			return createErr
		}

		if addErr := c.repo.AddMembers(txCtx, chatID, members); addErr != nil {
			return addErr
		}

		for _, memberID := range members {
			payload, marshalErr := json.Marshal(entity.MemberAddedEvent{
				ChatID: chatID,
				UserID: memberID,
			})
			if marshalErr != nil {
				return fmt.Errorf("marshal chat member added payload: %w", marshalErr)
			}

			if outboxErr := c.outbox.Save(txCtx, outboxEntity.Outbox{
				OutboxID:   uuid.New(),
				EntityName: outboxVO.ChatMemberAddedEntity,
				Status:     outboxVO.StatusPending,
				Payload:    payload,
			}); outboxErr != nil {
				return outboxErr
			}
		}

		if c.reader != nil {
			byChat, readErr := c.reader.BatchParticipants(txCtx, []uuid.UUID{chatID})
			if readErr != nil {
				return readErr
			}
			participants = byChat[chatID]
		}

		return nil
	}); err != nil {
		return CreateOut{}, err
	}

	return CreateOut{ChatID: chatID, Name: in.Name, Participants: participants}, nil
}

func (c *Create) members(in CreateIn) ([]uuid.UUID, error) {
	unique := map[uuid.UUID]struct{}{in.OwnerID: {}}
	members := []uuid.UUID{in.OwnerID}

	for _, raw := range in.MemberIDs {
		memberID, err := uuid.Parse(raw)
		if err != nil {
			return nil, chatErrors.ErrChatInvalidMembersLen
		}

		if _, exists := unique[memberID]; exists {
			continue
		}

		unique[memberID] = struct{}{}
		members = append(members, memberID)
	}

	if len(members) < 2 {
		return nil, chatErrors.ErrChatInvalidMembersLen
	}

	return members, nil
}
