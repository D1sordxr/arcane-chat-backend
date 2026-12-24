package message

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) CreateVoiceUpload(
	ctx context.Context,
	req *v1.CreateVoiceUploadRequest,
) (*v1.CreateVoiceUploadResponse, error) {
	callerID, err := handler.CallerID(ctx)
	if err != nil {
		return nil, err
	}

	if err = validate.Proto(req); err != nil {
		return nil, err
	}

	chatID, err := handler.ParseUUID(req.GetChatId(), "chat_id")
	if err != nil {
		return nil, err
	}

	out, err := h.uc.CreateVoiceUpload(ctx, command.CreateVoiceUploadIn{
		CallerID:    callerID,
		ChatID:      chatID,
		ContentType: req.GetContentType(),
		SizeBytes:   req.GetSizeBytes(),
	})
	if err != nil {
		return nil, err
	}

	return &v1.CreateVoiceUploadResponse{
		ObjectKey: out.ObjectKey,
		UploadUrl: out.UploadURL,
		ExpiresAt: timestamppb.New(out.ExpiresAt),
	}, nil
}
