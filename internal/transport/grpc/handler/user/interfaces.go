package user

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
)

//go:generate mockgen -source=interfaces.go -destination=mocks/handler_mocks.go -package=mocks

type useCase interface {
	Register(ctx context.Context, in command.RegisterIn) (command.RegisterOut, error)
	Login(ctx context.Context, in command.LoginIn) (command.LoginOut, error)
	Read(ctx context.Context, in query.ReadIn) (query.ReadOut, error)
	Search(ctx context.Context, in query.SearchIn) (query.SearchOut, error)
	ChatIDs(ctx context.Context, in query.ChatIDsIn) (query.ChatIDsOut, error)
}
