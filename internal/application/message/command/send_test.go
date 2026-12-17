package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port/mocks"
	chatErrors "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/chat/errors"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/vo"
	outboxEntity "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	outboxVO "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
)

func TestSendDeniesNonMember(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	repo := mocks.NewMockRepository(ctrl)

	senderID, chatID := uuid.New(), uuid.New()

	chats.EXPECT().IsMember(gomock.Any(), chatID, senderID).Return(false, nil)

	send := command.NewSend(repo, mocks.NewMockOutbox(ctrl), chats, mocks.NewMockTxManager(ctrl))

	_, err := send.Handle(context.Background(), command.SendIn{
		SenderID:       senderID,
		ChatID:         chatID,
		Content:        "hello",
		IdempotencyKey: uuid.New(),
	})

	if !errors.Is(err, chatErrors.ErrChatAccessDenied) {
		t.Fatalf("err = %v, want %v", err, chatErrors.ErrChatAccessDenied)
	}
}

func TestSendWritesMessageAndOutboxInOneTransaction(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	repo := mocks.NewMockRepository(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	senderID, chatID, idemKey := uuid.New(), uuid.New(), uuid.New()
	saved := entity.Message{
		ID:      42,
		UserID:  senderID,
		ChatID:  chatID,
		Type:    entity.TypeText,
		Content: "hello",
	}

	chats.EXPECT().IsMember(gomock.Any(), chatID, senderID).Return(true, nil)

	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})

	repo.EXPECT().
		Save(gomock.Any(), entity.Message{
			UserID:         senderID,
			ChatID:         chatID,
			Type:           entity.TypeText,
			Content:        "hello",
			IdempotencyKey: idemKey,
		}).
		Return(saved, true, nil)

	outbox.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, record outboxEntity.Outbox) error {
			if record.EntityName != outboxVO.MessageEntity {
				t.Errorf("entity name = %q, want %q", record.EntityName, outboxVO.MessageEntity)
			}
			if record.Status != outboxVO.StatusPending {
				t.Errorf("status = %q, want %q", record.Status, outboxVO.StatusPending)
			}
			if len(record.Payload) == 0 {
				t.Error("outbox payload is empty")
			}

			return nil
		})

	send := command.NewSend(repo, outbox, chats, tx)

	out, err := send.Handle(context.Background(), command.SendIn{
		SenderID:       senderID,
		ChatID:         chatID,
		Content:        "hello",
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}

	if out.Message.ID != saved.ID {
		t.Errorf("message id = %d, want %d", out.Message.ID, saved.ID)
	}
}

func TestSendDeduplicatesRetryWithoutWritingSecondOutbox(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	repo := mocks.NewMockRepository(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	senderID, chatID, idemKey := uuid.New(), uuid.New(), uuid.New()
	existing := entity.Message{
		ID:      42,
		UserID:  senderID,
		ChatID:  chatID,
		Type:    entity.TypeText,
		Content: "hello",
	}

	chats.EXPECT().IsMember(gomock.Any(), chatID, senderID).Return(true, nil)

	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})

	repo.EXPECT().
		Save(gomock.Any(), entity.Message{
			UserID:         senderID,
			ChatID:         chatID,
			Type:           entity.TypeText,
			Content:        "hello",
			IdempotencyKey: idemKey,
		}).
		Return(existing, false, nil)

	send := command.NewSend(repo, outbox, chats, tx)

	out, err := send.Handle(context.Background(), command.SendIn{
		SenderID:       senderID,
		ChatID:         chatID,
		Content:        "hello",
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("send retry: %v", err)
	}

	if out.Message.ID != existing.ID {
		t.Errorf("message id = %d, want %d", out.Message.ID, existing.ID)
	}
}

func TestSendVoiceWritesVoiceOutboxInOneTransaction(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	repo := mocks.NewMockVoiceRepository(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	senderID, chatID, idemKey := uuid.New(), uuid.New(), uuid.New()
	saved := entity.Message{
		ID:     77,
		UserID: senderID,
		ChatID: chatID,
		Type:   entity.TypeVoice,
		Voice: &entity.Voice{
			ObjectKey:       "chat/voice.webm",
			DurationSeconds: 12,
		},
	}

	chats.EXPECT().IsMember(gomock.Any(), chatID, senderID).Return(true, nil)

	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})

	repo.EXPECT().
		SaveVoice(gomock.Any(), vo.SaveVoiceData{
			UserID:          senderID,
			ChatID:          chatID,
			ObjectKey:       "chat/voice.webm",
			DurationSeconds: 12,
			IdempotencyKey:  idemKey,
		}).
		Return(saved, true, nil)

	outbox.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, record outboxEntity.Outbox) error {
			if record.EntityName != outboxVO.MessageEntity {
				t.Errorf("entity name = %q, want %q", record.EntityName, outboxVO.MessageEntity)
			}
			var decoded entity.Message
			if err := json.Unmarshal(record.Payload, &decoded); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			if decoded.Type != entity.TypeVoice || decoded.Voice == nil || decoded.Voice.ObjectKey != "chat/voice.webm" {
				t.Errorf("decoded voice outbox = %+v", decoded)
			}
			return nil
		})

	sendVoice := command.NewSendVoice(repo, outbox, chats, tx)

	out, err := sendVoice.Handle(context.Background(), command.SendVoiceIn{
		SenderID:        senderID,
		ChatID:          chatID,
		ObjectKey:       "chat/voice.webm",
		DurationSeconds: 12,
		IdempotencyKey:  idemKey,
	})
	if err != nil {
		t.Fatalf("send voice: %v", err)
	}
	if out.Message.ID != 77 || out.Message.Voice == nil || out.Message.Voice.DurationSeconds != 12 {
		t.Errorf("out = %+v", out)
	}
}

func TestSendVoiceDeduplicatesRetryWithoutSecondOutbox(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	repo := mocks.NewMockVoiceRepository(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	senderID, chatID, idemKey := uuid.New(), uuid.New(), uuid.New()
	existing := entity.Message{
		ID:     77,
		UserID: senderID,
		ChatID: chatID,
		Type:   entity.TypeVoice,
		Voice: &entity.Voice{
			ObjectKey:       "chat/voice.webm",
			DurationSeconds: 12,
		},
	}

	chats.EXPECT().IsMember(gomock.Any(), chatID, senderID).Return(true, nil)
	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
	repo.EXPECT().
		SaveVoice(gomock.Any(), gomock.Any()).
		Return(existing, false, nil)

	sendVoice := command.NewSendVoice(repo, outbox, chats, tx)
	out, err := sendVoice.Handle(context.Background(), command.SendVoiceIn{
		SenderID:        senderID,
		ChatID:          chatID,
		ObjectKey:       "chat/voice.webm",
		DurationSeconds: 12,
		IdempotencyKey:  idemKey,
	})
	if err != nil {
		t.Fatalf("send voice retry: %v", err)
	}
	if out.Message.ID != 77 {
		t.Errorf("message id = %d, want 77", out.Message.ID)
	}
}
