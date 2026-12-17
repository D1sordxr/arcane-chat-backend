package query

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

type List struct {
	reader port.Reader
}

func NewList(reader port.Reader) *List {
	return &List{reader: reader}
}

type ListIn struct{}

type ListOut struct {
	Users []domainUser.User
}

func (q *List) Handle(ctx context.Context, _ ListIn) (ListOut, error) {
	users, err := q.reader.All(ctx)
	if err != nil {
		return ListOut{}, err
	}

	return ListOut{Users: users}, nil
}
