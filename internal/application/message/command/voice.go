package command

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

type CreateVoiceUpload struct {
	uploads port.UploadService
	chats   port.ChatValidator
}

func NewCreateVoiceUpload(uploads port.UploadService, chats port.ChatValidator) *CreateVoiceUpload {
	return &CreateVoiceUpload{uploads: uploads, chats: chats}
}

type CreateVoiceUploadIn struct {
	CallerID    uuid.UUID
	ChatID      uuid.UUID
	ContentType string
	SizeBytes   int64
}

type CreateVoiceUploadOut struct {
	ObjectKey string
	UploadURL string
	ExpiresAt time.Time
}

func (c *CreateVoiceUpload) Handle(ctx context.Context, in CreateVoiceUploadIn) (CreateVoiceUploadOut, error) {
	isMember, err := c.chats.IsMember(ctx, in.ChatID, in.CallerID)
	if err != nil {
		return CreateVoiceUploadOut{}, err
	}

	if !isMember {
		return CreateVoiceUploadOut{}, domainChat.ErrAccessDenied
	}

	objectKey := domainMessage.NewVoiceObjectKey(in.ChatID)

	uploadURL, expiresAt, err := c.uploads.PresignedPut(ctx, objectKey, in.ContentType, in.SizeBytes)
	if err != nil {
		return CreateVoiceUploadOut{}, err
	}

	return CreateVoiceUploadOut{
		ObjectKey: objectKey,
		UploadURL: uploadURL,
		ExpiresAt: expiresAt,
	}, nil
}

type SendVoice struct {
	repo   port.VoiceRepository
	outbox port.Outbox
	chats  port.ChatValidator
	tx     port.TxManager
}

func NewSendVoice(
	repo port.VoiceRepository,
	outbox port.Outbox,
	chats port.ChatValidator,
	tx port.TxManager,
) *SendVoice {
	return &SendVoice{repo: repo, outbox: outbox, chats: chats, tx: tx}
}

type SendVoiceIn struct {
	SenderID        uuid.UUID
	ChatID          uuid.UUID
	ObjectKey       string
	DurationSeconds int
	IdempotencyKey  uuid.UUID
}

type SendVoiceOut struct {
	Message domainMessage.Message
}

func (c *SendVoice) Handle(ctx context.Context, in SendVoiceIn) (SendVoiceOut, error) {
	isMember, err := c.chats.IsMember(ctx, in.ChatID, in.SenderID)
	if err != nil {
		return SendVoiceOut{}, err
	}

	if !isMember {
		return SendVoiceOut{}, domainChat.ErrAccessDenied
	}

	if err = domainMessage.ValidateVoiceObjectKey(in.ChatID, in.ObjectKey); err != nil {
		return SendVoiceOut{}, err
	}

	voice := domainMessage.SaveVoiceData{
		UserID:          in.SenderID,
		ChatID:          in.ChatID,
		ObjectKey:       in.ObjectKey,
		DurationSeconds: in.DurationSeconds,
		IdempotencyKey:  in.IdempotencyKey,
	}

	var saved domainMessage.Message

	if err = c.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		var created bool
		saved, created, err = c.repo.SaveVoice(txCtx, voice)
		if err != nil {
			return err
		}

		if !created {
			return nil
		}

		payload, marshalErr := json.Marshal(saved)
		if marshalErr != nil {
			return fmt.Errorf("marshal voice outbox payload: %w", marshalErr)
		}

		return c.outbox.Save(txCtx, domainOutbox.Outbox{
			OutboxID:   uuid.New(),
			EntityName: domainOutbox.EntityMessage,
			Status:     domainOutbox.StatusPending,
			Payload:    payload,
		})
	}); err != nil {
		return SendVoiceOut{}, err
	}

	return SendVoiceOut{Message: saved}, nil
}
