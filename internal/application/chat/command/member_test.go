package command_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/chat/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/chat/port/mocks"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

func TestAddMemberWritesOutboxEventInTransaction(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	chats := mocks.NewMockValidator(ctrl)
	users := mocks.NewMockUserValidator(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	callerID, chatID, newUserID := uuid.New(), uuid.New(), uuid.New()

	chats.EXPECT().IsMember(gomock.Any(), chatID, callerID).Return(true, nil)
	users.EXPECT().ValidateByID(gomock.Any(), newUserID).Return(nil)
	chats.EXPECT().IsMember(gomock.Any(), chatID, newUserID).Return(false, nil)

	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
	repo.EXPECT().AddMember(gomock.Any(), chatID, newUserID).Return(nil)
	outbox.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, record domainOutbox.Outbox) error {
			if record.EntityName != domainOutbox.EntityChatMemberAdded {
				t.Errorf("entity name = %q, want %q", record.EntityName, domainOutbox.EntityChatMemberAdded)
			}
			if record.Status != domainOutbox.StatusPending {
				t.Errorf("status = %q, want %q", record.Status, domainOutbox.StatusPending)
			}
			var ev domainChat.MemberAddedEvent
			if err := json.Unmarshal(record.Payload, &ev); err != nil {
				t.Fatalf("unmarshal event: %v", err)
			}
			if ev.ChatID != chatID || ev.UserID != newUserID {
				t.Errorf("event = %+v, want chat=%s user=%s", ev, chatID, newUserID)
			}
			return nil
		})

	cmd := command.NewAddMember(repo, chats, users, outbox, tx)
	if _, err := cmd.Handle(context.Background(), command.AddMemberIn{
		CallerID: callerID,
		ChatID:   chatID,
		UserID:   newUserID,
	}); err != nil {
		t.Fatalf("AddMember() err = %v", err)
	}
}

func TestCreateChatWritesMemberAddedOutboxForAllMembers(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	users := mocks.NewMockUserValidator(ctrl)
	reader := mocks.NewMockPreviewReader(ctrl)
	outbox := mocks.NewMockOutbox(ctrl)
	tx := mocks.NewMockTxManager(ctrl)

	ownerID, memberID := uuid.New(), uuid.New()
	seenUsers := make(map[uuid.UUID]bool)

	users.EXPECT().ValidateMultiple(gomock.Any(), []uuid.UUID{ownerID, memberID}).Return(nil)
	tx.EXPECT().
		WithTransaction(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
	repo.EXPECT().Create(gomock.Any(), gomock.Any(), "general").Return(nil)
	repo.EXPECT().AddMembers(gomock.Any(), gomock.Any(), []uuid.UUID{ownerID, memberID}).Return(nil)

	outbox.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		Times(2).
		DoAndReturn(func(_ context.Context, record domainOutbox.Outbox) error {
			if record.EntityName != domainOutbox.EntityChatMemberAdded {
				t.Errorf("entity name = %q, want %q", record.EntityName, domainOutbox.EntityChatMemberAdded)
			}
			var ev domainChat.MemberAddedEvent
			if err := json.Unmarshal(record.Payload, &ev); err != nil {
				t.Fatalf("unmarshal event: %v", err)
			}
			seenUsers[ev.UserID] = true
			return nil
		})

	reader.EXPECT().
		BatchParticipants(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, chatIDs []uuid.UUID) (map[uuid.UUID][]domainChat.Participant, error) {
			return map[uuid.UUID][]domainChat.Participant{
				chatIDs[0]: {
					{UserID: ownerID, Username: "alice"},
					{UserID: memberID, Username: "bob"},
				},
			}, nil
		})

	cmd := command.NewCreate(repo, users, reader, outbox, tx)
	out, err := cmd.Handle(context.Background(), command.CreateIn{
		OwnerID:   ownerID,
		Name:      "general",
		MemberIDs: []string{memberID.String()},
	})
	if err != nil {
		t.Fatalf("Create() err = %v", err)
	}
	if out.ChatID == uuid.Nil {
		t.Fatal("ChatID is nil")
	}
	if !seenUsers[ownerID] || !seenUsers[memberID] {
		t.Errorf("outbox events missing members: %v", seenUsers)
	}
	if len(out.Participants) != 2 {
		t.Errorf("Participants len = %d, want 2", len(out.Participants))
	}
}
