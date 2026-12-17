package interceptor

import (
	"context"
	"log/slog"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	grpcerrors "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/errors"
)

type Recovery struct {
	log *slog.Logger
}

func NewRecovery(log *slog.Logger) *Recovery {
	return &Recovery{log: log}
}

func (r *Recovery) Unary() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (resp any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				r.log.ErrorContext(ctx, "gRPC handler panicked",
					"method", info.FullMethod,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				err = grpcerrors.New(codes.Internal, grpcerrors.ReasonInternal, "internal error")
			}
		}()

		return handler(ctx, req)
	}
}
