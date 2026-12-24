package message_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	messageHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/message"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/message/mocks"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/identity"
)

func TestCreateVoiceUploadPassesTypeAndSize(t *testing.T) {
	t.Parallel()

	uc := mocks.NewMockuseCase(gomock.NewController(t))
	callerID, chatID := uuid.New(), uuid.New()

	uc.EXPECT().
		CreateVoiceUpload(gomock.Any(), command.CreateVoiceUploadIn{
			CallerID:    callerID,
			ChatID:      chatID,
			ContentType: "audio/webm",
			SizeBytes:   2048,
		}).
		Return(command.CreateVoiceUploadOut{
			ObjectKey: "key",
			UploadURL: "https://minio.example.invalid/signed",
			ExpiresAt: time.Now(),
		}, nil)

	ctx := identity.With(t.Context(), identity.Identity{UserID: callerID})

	resp, err := messageHandler.NewHandler(uc).CreateVoiceUpload(ctx, &v1.CreateVoiceUploadRequest{
		ChatId:      chatID.String(),
		ContentType: "audio/webm",
		SizeBytes:   2048,
	})
	if err != nil {
		t.Fatalf("CreateVoiceUpload() err = %v", err)
	}
	if resp.GetUploadUrl() != "https://minio.example.invalid/signed" {
		t.Errorf("upload_url = %q", resp.GetUploadUrl())
	}
}

func TestCreateVoiceUploadRejectsInvalidTypeAndSize(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		contentType string
		sizeBytes   int64
	}{
		"type_not_audio":     {contentType: "text/html", sizeBytes: 2048},
		"type_with_codecs":   {contentType: "audio/webm;codecs=opus", sizeBytes: 2048},
		"empty_file":         {contentType: "audio/webm", sizeBytes: 0},
		"size_above_maximum": {contentType: "audio/webm", sizeBytes: 10<<20 + 1},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := identity.With(t.Context(), identity.Identity{UserID: uuid.New()})
			h := messageHandler.NewHandler(mocks.NewMockuseCase(gomock.NewController(t)))

			_, err := h.CreateVoiceUpload(ctx, &v1.CreateVoiceUploadRequest{
				ChatId:      uuid.NewString(),
				ContentType: tc.contentType,
				SizeBytes:   tc.sizeBytes,
			})

			if _, ok := errors.AsType[*validate.Error](err); !ok {
				t.Fatalf("err = %v, want a validation error", err)
			}
		})
	}
}
