package user

//go:generate ifacemaker -f usecase.go -s UseCaseImpl -i UseCase -p user -o usecase_interface.go

//go:generate gowrap gen -g -p . -i UseCase -t $GOWRAP_OP_TPL -o usecase_with_tracing.go -v "OpPrefix=user.UseCase"

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
)

type UseCaseImpl struct {
	register *command.Register
	login    *command.Login

	read    *query.Read
	search  *query.Search
	chatIDs *query.ChatIDs
}

func NewUseCase(
	repo port.Repository,
	provider port.Provider,
	reader port.Reader,
	chatIDsReader port.ChatIDsReader,
	tokens port.TokenCreator,
) *UseCaseImpl {
	return &UseCaseImpl{
		register: command.NewRegister(repo),
		login:    command.NewLogin(provider, tokens),

		read:    query.NewRead(reader),
		search:  query.NewSearch(reader),
		chatIDs: query.NewChatIDs(chatIDsReader),
	}
}

func (u *UseCaseImpl) Register(ctx context.Context, in command.RegisterIn) (command.RegisterOut, error) {
	return u.register.Handle(ctx, in)
}

func (u *UseCaseImpl) Login(ctx context.Context, in command.LoginIn) (command.LoginOut, error) {
	return u.login.Handle(ctx, in)
}

func (u *UseCaseImpl) Read(ctx context.Context, in query.ReadIn) (query.ReadOut, error) {
	return u.read.Handle(ctx, in)
}

func (u *UseCaseImpl) Search(ctx context.Context, in query.SearchIn) (query.SearchOut, error) {
	return u.search.Handle(ctx, in)
}

func (u *UseCaseImpl) ChatIDs(ctx context.Context, in query.ChatIDsIn) (query.ChatIDsOut, error) {
	return u.chatIDs.Handle(ctx, in)
}
