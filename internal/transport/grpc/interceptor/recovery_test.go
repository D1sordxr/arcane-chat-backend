package interceptor_test

import (
	"context"
	"testing"

	logging "github.com/D1sordxr/packages/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/interceptor"
)

func TestRecoveryConvertsPanicToInternalStatus(t *testing.T) {
	t.Parallel()

	rec := interceptor.NewRecovery(logging.Discard())
	unary := rec.Unary()

	_, err := unary(
		context.Background(),
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/arcanechat.v1.UserService/SearchUsers"},
		func(context.Context, any) (any, error) {
			panic("boom")
		},
	)

	if status.Code(err) != codes.Internal {
		t.Fatalf("status.Code(err) = %v, want Internal", status.Code(err))
	}
}
