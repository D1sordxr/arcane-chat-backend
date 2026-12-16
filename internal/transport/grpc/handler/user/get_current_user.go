package user

import (
	"context"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) GetCurrentUser(
	ctx context.Context,
	_ *v1.GetCurrentUserRequest,
) (*v1.GetCurrentUserResponse, error) {
	callerID, err := handler.CallerID(ctx)
	if err != nil {
		return nil, err
	}

	out, err := h.uc.Read(ctx, query.ReadIn{UserID: callerID})
	if err != nil {
		return nil, err
	}

	return &v1.GetCurrentUserResponse{User: toProtoUser(out.User)}, nil
}
