package user_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	userHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/identity"
)

type stubUserUseCase struct {
	searchFn  func(ctx context.Context, in query.SearchIn) (query.SearchOut, error)
	chatIDsFn func(ctx context.Context, in query.ChatIDsIn) (query.ChatIDsOut, error)
}

func (s *stubUserUseCase) Register(context.Context, command.RegisterIn) (command.RegisterOut, error) {
	return command.RegisterOut{}, nil
}

func (s *stubUserUseCase) Login(context.Context, command.LoginIn) (command.LoginOut, error) {
	return command.LoginOut{}, nil
}

func (s *stubUserUseCase) Read(context.Context, query.ReadIn) (query.ReadOut, error) {
	return query.ReadOut{}, nil
}

func (s *stubUserUseCase) Search(ctx context.Context, in query.SearchIn) (query.SearchOut, error) {
	return s.searchFn(ctx, in)
}

func (s *stubUserUseCase) ChatIDs(ctx context.Context, in query.ChatIDsIn) (query.ChatIDsOut, error) {
	return s.chatIDsFn(ctx, in)
}

func TestListUserChatIdsAllowsOwnUser(t *testing.T) {
	t.Parallel()

	callerID := uuid.New()
	chat1, chat2 := uuid.New(), uuid.New()

	h := userHandler.NewHandler(&stubUserUseCase{
		chatIDsFn: func(_ context.Context, in query.ChatIDsIn) (query.ChatIDsOut, error) {
			if in.UserID != callerID {
				t.Errorf("in.UserID = %s, want %s", in.UserID, callerID)
			}
			return query.ChatIDsOut{ChatIDs: []uuid.UUID{chat1, chat2}}, nil
		},
	})

	ctx := identity.With(context.Background(), identity.Identity{UserID: callerID})
	resp, err := h.ListUserChatIds(ctx, &v1.ListUserChatIdsRequest{UserId: callerID.String()})
	if err != nil {
		t.Fatalf("ListUserChatIds() err = %v", err)
	}

	want := []string{chat1.String(), chat2.String()}
	if !slices.Equal(resp.GetChatIds(), want) {
		t.Errorf("chat_ids = %v, want %v", resp.GetChatIds(), want)
	}
}

func TestListUserChatIdsDeniesOtherUser(t *testing.T) {
	t.Parallel()

	callerID := uuid.New()
	otherID := uuid.New()

	h := userHandler.NewHandler(&stubUserUseCase{
		chatIDsFn: func(context.Context, query.ChatIDsIn) (query.ChatIDsOut, error) {
			t.Fatal("ChatIDs usecase should not be called for another user")
			return query.ChatIDsOut{}, nil
		},
	})

	ctx := identity.With(context.Background(), identity.Identity{UserID: callerID})
	_, err := h.ListUserChatIds(ctx, &v1.ListUserChatIdsRequest{UserId: otherID.String()})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
	}
}

func TestListUserChatIdsRequiresCaller(t *testing.T) {
	t.Parallel()

	h := userHandler.NewHandler(&stubUserUseCase{})
	_, err := h.ListUserChatIds(context.Background(), &v1.ListUserChatIdsRequest{UserId: uuid.NewString()})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}
