package user

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) ListUserChatIds(
	ctx context.Context,
	req *v1.ListUserChatIdsRequest,
) (*v1.ListUserChatIdsResponse, error) {
	callerID, err := handler.CallerID(ctx)
	if err != nil {
		return nil, err
	}

	if err = validate.Proto(req); err != nil {
		return nil, err
	}

	userID, err := handler.ParseUUID(req.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}

	if callerID != userID {
		return nil, status.Error(codes.PermissionDenied, "cannot list another user's chats")
	}

	out, err := h.uc.ChatIDs(ctx, query.ChatIDsIn{UserID: userID})
	if err != nil {
		return nil, err
	}

	chatIDs := make([]string, 0, len(out.ChatIDs))
	for _, chatID := range out.ChatIDs {
		chatIDs = append(chatIDs, chatID.String())
	}

	return &v1.ListUserChatIdsResponse{ChatIds: chatIDs}, nil
}
