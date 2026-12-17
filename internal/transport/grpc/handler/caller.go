package handler

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	grpcerrors "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/errors"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/identity"
)

var ErrUnauthenticated = grpcerrors.New(
	codes.Unauthenticated,
	grpcerrors.ReasonAuthRequired,
	"authentication required",
)

func CallerID(ctx context.Context) (uuid.UUID, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return uuid.Nil, ErrUnauthenticated
	}

	return caller.UserID, nil
}
