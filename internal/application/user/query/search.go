package query

import (
	"context"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 100
)

type Search struct {
	reader port.Reader
}

func NewSearch(reader port.Reader) *Search {
	return &Search{reader: reader}
}

type SearchIn struct {
	Query  string
	Limit  int
	Cursor domainUser.SearchCursor
}

type SearchOut struct {
	Users      []domainUser.Summary
	NextCursor domainUser.SearchCursor
	HasMore    bool
}

func (q *Search) Handle(ctx context.Context, in SearchIn) (SearchOut, error) {
	limit := in.Limit
	switch {
	case limit <= 0:
		limit = defaultSearchLimit
	case limit > maxSearchLimit:
		limit = maxSearchLimit
	}

	users, err := q.reader.Search(ctx, domainUser.SearchFilter{
		Query:  in.Query,
		Limit:  limit + 1,
		Cursor: in.Cursor,
	})
	if err != nil {
		return SearchOut{}, err
	}

	if len(users) <= limit {
		return SearchOut{Users: users}, nil
	}

	users = users[:limit]
	last := users[limit-1]

	return SearchOut{
		Users:      users,
		NextCursor: domainUser.SearchCursor{Username: last.Username, UserID: last.UserID},
		HasMore:    true,
	}, nil
}
