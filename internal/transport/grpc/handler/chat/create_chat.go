package chat

import (
	"context"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/chat/command"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) CreateChat(
	ctx context.Context,
	req *v1.CreateChatRequest,
) (*v1.CreateChatResponse, error) {
	callerID, err := handler.CallerID(ctx)
	if err != nil {
		return nil, err
	}

	if err = validate.Proto(req); err != nil {
		return nil, err
	}

	out, err := h.uc.Create(ctx, command.CreateIn{
		OwnerID:   callerID,
		Name:      req.GetName(),
		MemberIDs: req.GetMemberIds(),
	})
	if err != nil {
		return nil, err
	}

	return &v1.CreateChatResponse{
		Chat: toProtoChatPreview(domainChat.Preview{
			ChatID:       out.ChatID,
			Name:         out.Name,
			Participants: out.Participants,
		}),
	}, nil
}
