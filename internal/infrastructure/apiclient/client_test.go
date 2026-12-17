package apiclient_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/apiclient"
)

type stubConn struct {
	invoke func(ctx context.Context, method string, args, reply any) error
}

func (s *stubConn) Invoke(
	ctx context.Context,
	method string,
	args any,
	reply any,
	_ ...grpc.CallOption,
) error {
	return s.invoke(ctx, method, args, reply)
}

func (*stubConn) NewStream(
	context.Context,
	*grpc.StreamDesc,
	string,
	...grpc.CallOption,
) (grpc.ClientStream, error) {
	return nil, status.Error(codes.Unimplemented, "streams unused")
}

func TestListUserChatIDsForwardsBearerToken(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	wantChats := []string{uuid.NewString(), uuid.NewString()}

	conn := &stubConn{
		invoke: func(ctx context.Context, method string, args, reply any) error {
			if method != v1.UserService_ListUserChatIds_FullMethodName {
				t.Errorf("method = %q, want %q", method, v1.UserService_ListUserChatIds_FullMethodName)
			}
			md, ok := metadata.FromOutgoingContext(ctx)
			if !ok {
				t.Fatal("missing outgoing metadata")
			}
			if got := md.Get("authorization"); !slices.Equal(got, []string{"Bearer tok-123"}) {
				t.Errorf("authorization = %v, want [Bearer tok-123]", got)
			}
			in := args.(*v1.ListUserChatIdsRequest)
			if in.GetUserId() != userID.String() {
				t.Errorf("user_id = %q, want %q", in.GetUserId(), userID.String())
			}
			reply.(*v1.ListUserChatIdsResponse).ChatIds = wantChats
			return nil
		},
	}

	c := apiclient.New(conn)
	got, err := c.ListUserChatIDs(context.Background(), "tok-123", userID)
	if err != nil {
		t.Fatalf("ListUserChatIDs() err = %v", err)
	}
	if !slices.Equal(got, wantChats) {
		t.Errorf("chat ids = %v, want %v", got, wantChats)
	}
}

func TestSendMessageGeneratesIdempotencyKeyAndMapsMessage(t *testing.T) {
	t.Parallel()

	chatID := uuid.NewString()
	senderID := uuid.NewString()
	createdAt := time.Date(2026, 12, 17, 1, 2, 3, 0, time.UTC)

	conn := &stubConn{
		invoke: func(ctx context.Context, method string, args, reply any) error {
			if method != v1.MessageService_SendMessage_FullMethodName {
				t.Errorf("method = %q, want %q", method, v1.MessageService_SendMessage_FullMethodName)
			}
			md, _ := metadata.FromOutgoingContext(ctx)
			if got := md.Get("authorization"); !slices.Equal(got, []string{"Bearer tok-abc"}) {
				t.Errorf("authorization = %v, want [Bearer tok-abc]", got)
			}
			in := args.(*v1.SendMessageRequest)
			if in.GetChatId() != chatID || in.GetContent() != "hello" {
				t.Errorf("req = (%q, %q), want (%q, hello)", in.GetChatId(), in.GetContent(), chatID)
			}
			if _, err := uuid.Parse(in.GetIdempotencyKey()); err != nil {
				t.Errorf("generated idempotency_key %q is not a valid uuid: %v", in.GetIdempotencyKey(), err)
			}

			reply.(*v1.SendMessageResponse).Message = &v1.Message{
				MessageId: 42,
				ChatId:    chatID,
				SenderId:  senderID,
				Content:   "hello",
				CreatedAt: timestamppb.New(createdAt),
			}
			return nil
		},
	}

	c := apiclient.New(conn)
	got, err := c.SendMessage(context.Background(), "tok-abc", chatID, "hello", "")
	if err != nil {
		t.Fatalf("SendMessage() err = %v", err)
	}
	if got.ID != 42 || got.ChatID != chatID || got.UserID != senderID || got.Content != "hello" || !got.Timestamp.Equal(createdAt) {
		t.Errorf("got = %+v", got)
	}
}

func TestSendMessagePreservesGRPCStatusCode(t *testing.T) {
	t.Parallel()

	conn := &stubConn{
		invoke: func(context.Context, string, any, any) error {
			return status.Error(codes.PermissionDenied, "not a member")
		},
	}

	c := apiclient.New(conn)
	_, err := c.SendMessage(context.Background(), "tok", uuid.NewString(), "hello", uuid.NewString())
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("status.Code(err) = %v, want PermissionDenied", status.Code(err))
	}
}
