package user

import (
	"context"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
)

func (h *HandlerImpl) SearchUsers(
	ctx context.Context,
	req *v1.SearchUsersRequest,
) (*v1.SearchUsersResponse, error) {
	if err := validate.Proto(req); err != nil {
		return nil, err
	}

	cursor, err := decodeCursor(req.GetCursor())
	if err != nil {
		return nil, err
	}

	out, err := h.uc.Search(ctx, query.SearchIn{
		Query:  req.GetQuery(),
		Limit:  int(req.GetLimit()),
		Cursor: cursor,
	})
	if err != nil {
		return nil, err
	}

	users := make([]*v1.UserSummary, 0, len(out.Users))
	for _, user := range out.Users {
		users = append(users, &v1.UserSummary{
			UserId:   user.UserID.String(),
			Username: user.Username,
		})
	}

	resp := &v1.SearchUsersResponse{Users: users}
	if out.HasMore {
		resp.NextCursor = encodeCursor(out.NextCursor)
	}

	return resp, nil
}
