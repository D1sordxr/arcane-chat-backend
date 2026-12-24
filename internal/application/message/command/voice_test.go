package command_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port/mocks"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
)

func TestCreateVoiceUploadSignsDeclaredTypeAndSize(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	uploads := mocks.NewMockUploadService(ctrl)
	chats := mocks.NewMockChatValidator(ctrl)

	callerID, chatID := uuid.New(), uuid.New()
	expiresAt := time.Now().Add(time.Minute)

	var signedKey string

	chats.EXPECT().IsMember(gomock.Any(), chatID, callerID).Return(true, nil)
	uploads.EXPECT().
		PresignedPut(gomock.Any(), gomock.Any(), "audio/ogg", int64(4096)).
		Do(func(_ any, objectKey, _ string, _ int64) { signedKey = objectKey }).
		Return("https://minio.example.invalid/signed", expiresAt, nil)

	out, err := command.NewCreateVoiceUpload(uploads, chats).Handle(t.Context(), command.CreateVoiceUploadIn{
		CallerID:    callerID,
		ChatID:      chatID,
		ContentType: "audio/ogg",
		SizeBytes:   4096,
	})
	if err != nil {
		t.Fatalf("Handle() err = %v", err)
	}

	if out.ObjectKey != signedKey {
		t.Errorf("object key = %q, want the signed key %q", out.ObjectKey, signedKey)
	}
	if !strings.HasPrefix(out.ObjectKey, chatID.String()+"/") {
		t.Errorf("object key = %q, want prefix %q", out.ObjectKey, chatID.String()+"/")
	}
	if out.UploadURL != "https://minio.example.invalid/signed" {
		t.Errorf("upload url = %q", out.UploadURL)
	}
	if !out.ExpiresAt.Equal(expiresAt) {
		t.Errorf("expires at = %v, want %v", out.ExpiresAt, expiresAt)
	}
}

func TestCreateVoiceUploadDeniesNonMember(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)

	callerID, chatID := uuid.New(), uuid.New()

	chats.EXPECT().IsMember(gomock.Any(), chatID, callerID).Return(false, nil)

	_, err := command.NewCreateVoiceUpload(mocks.NewMockUploadService(ctrl), chats).
		Handle(t.Context(), command.CreateVoiceUploadIn{
			CallerID:    callerID,
			ChatID:      chatID,
			ContentType: "audio/webm",
			SizeBytes:   1024,
		})
	if !errors.Is(err, domainChat.ErrAccessDenied) {
		t.Fatalf("err = %v, want %v", err, domainChat.ErrAccessDenied)
	}
}
