package query

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
)

type List struct {
	reader port.Reader
}

func NewList(reader port.Reader) *List {
	return &List{reader: reader}
}

type ListIn struct{}

type ListOut struct {
	Users []entity.User
}

func (q *List) Handle(ctx context.Context, _ ListIn) (ListOut, error) {
	users, err := q.reader.All(ctx)
	if err != nil {
		return ListOut{}, err
	}

	return ListOut{Users: users}, nil
}
