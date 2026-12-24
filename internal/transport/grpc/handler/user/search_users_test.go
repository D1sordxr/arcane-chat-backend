package user_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	userHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user"
)

func TestSearchUsersCursorRoundTrip(t *testing.T) {
	t.Parallel()

	last := domainUser.Summary{UserID: uuid.New(), Username: "Alice_01"}
	wantCursor := domainUser.SearchCursor{Username: last.Username, UserID: last.UserID}

	var calls []query.SearchIn
	h := userHandler.NewHandler(&stubUserUseCase{
		searchFn: func(_ context.Context, in query.SearchIn) (query.SearchOut, error) {
			calls = append(calls, in)
			if len(calls) == 1 {
				return query.SearchOut{Users: []domainUser.Summary{last}, NextCursor: wantCursor, HasMore: true}, nil
			}
			return query.SearchOut{}, nil
		},
	})

	first, err := h.SearchUsers(t.Context(), &v1.SearchUsersRequest{Query: "al", Limit: 1})
	if err != nil {
		t.Fatalf("first page err = %v", err)
	}
	if len(first.GetUsers()) != 1 ||
		first.GetUsers()[0].GetUserId() != last.UserID.String() ||
		first.GetUsers()[0].GetUsername() != last.Username {
		t.Errorf("users = %v, want %+v", first.GetUsers(), last)
	}
	if first.GetNextCursor() == "" {
		t.Fatal("next_cursor is empty although there is a next page")
	}

	second, err := h.SearchUsers(t.Context(), &v1.SearchUsersRequest{
		Query:  "al",
		Limit:  1,
		Cursor: first.GetNextCursor(),
	})
	if err != nil {
		t.Fatalf("second page err = %v", err)
	}
	if second.GetNextCursor() != "" {
		t.Errorf("last page next_cursor = %q, want empty", second.GetNextCursor())
	}

	if calls[0].Cursor != (domainUser.SearchCursor{}) {
		t.Errorf("first page cursor = %+v, want zero", calls[0].Cursor)
	}
	if calls[1].Cursor != wantCursor {
		t.Errorf("second page cursor = %+v, want %+v", calls[1].Cursor, wantCursor)
	}
}

func TestSearchUsersCursorFitsContractLimit(t *testing.T) {
	t.Parallel()

	h := userHandler.NewHandler(&stubUserUseCase{
		searchFn: func(context.Context, query.SearchIn) (query.SearchOut, error) {
			return query.SearchOut{
				NextCursor: domainUser.SearchCursor{Username: strings.Repeat("a", 255), UserID: uuid.New()},
				HasMore:    true,
			}, nil
		},
	})

	resp, err := h.SearchUsers(t.Context(), &v1.SearchUsersRequest{Query: "aa"})
	if err != nil {
		t.Fatalf("SearchUsers() err = %v", err)
	}
	if _, err = h.SearchUsers(t.Context(), &v1.SearchUsersRequest{Query: "aa", Cursor: resp.GetNextCursor()}); err != nil {
		t.Fatalf("longest cursor rejected: %v", err)
	}
}

func TestSearchUsersRejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	encode := func(username string) string {
		return base64.RawURLEncoding.EncodeToString(append(id[:], username...))
	}

	cases := []struct {
		name  string
		req   *v1.SearchUsersRequest
		field string
	}{
		{name: "no_query", req: &v1.SearchUsersRequest{}, field: "query"},
		{name: "one_character", req: &v1.SearchUsersRequest{Query: "a"}, field: "query"},
		{name: "only_spaces", req: &v1.SearchUsersRequest{Query: "   "}, field: "query"},
		{name: "outer_space", req: &v1.SearchUsersRequest{Query: "al "}, field: "query"},
		{name: "null_byte", req: &v1.SearchUsersRequest{Query: "a\x00b"}, field: "query"},
		{name: "too_long", req: &v1.SearchUsersRequest{Query: strings.Repeat("a", 255)}, field: "query"},
		{name: "negative_limit", req: &v1.SearchUsersRequest{Query: "al", Limit: -1}, field: "limit"},
		{name: "limit_above_max", req: &v1.SearchUsersRequest{Query: "al", Limit: 101}, field: "limit"},
		{name: "cursor_not_base64", req: &v1.SearchUsersRequest{Query: "al", Cursor: "%%%"}, field: "cursor"},
		{name: "cursor_too_short", req: &v1.SearchUsersRequest{Query: "al", Cursor: "MTIz"}, field: "cursor"},
		{name: "cursor_without_name", req: &v1.SearchUsersRequest{Query: "al", Cursor: encode("")}, field: "cursor"},
		{name: "cursor_null_byte", req: &v1.SearchUsersRequest{Query: "al", Cursor: encode("a\x00b")}, field: "cursor"},
		{name: "cursor_bad_utf8", req: &v1.SearchUsersRequest{Query: "al", Cursor: encode("\xff\xfe")}, field: "cursor"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := userHandler.NewHandler(&stubUserUseCase{
				searchFn: func(context.Context, query.SearchIn) (query.SearchOut, error) {
					t.Error("usecase should not be called")
					return query.SearchOut{}, nil
				},
			})

			_, err := h.SearchUsers(t.Context(), tc.req)

			var validationErr *validate.Error
			if !errors.As(err, &validationErr) {
				t.Fatalf("err = %v, want *validate.Error", err)
			}
			if got := validationErr.Violations[0].Field; got != tc.field {
				t.Errorf("field = %q, want %q", got, tc.field)
			}
		})
	}
}

func TestSearchUsersAcceptsBoundaryQueries(t *testing.T) {
	t.Parallel()

	queries := []string{
		"al",
		"_%",
		"ivan petrov",
		"Иван",
		"alice@example.com",
		strings.Repeat("a", 254),
	}

	for _, value := range queries {
		var got string
		h := userHandler.NewHandler(&stubUserUseCase{
			searchFn: func(_ context.Context, in query.SearchIn) (query.SearchOut, error) {
				got = in.Query
				return query.SearchOut{}, nil
			},
		})

		if _, err := h.SearchUsers(t.Context(), &v1.SearchUsersRequest{Query: value, Limit: 100}); err != nil {
			t.Errorf("query %q rejected: %v", value, err)
			continue
		}
		if got != value {
			t.Errorf("usecase query = %q, want %q", got, value)
		}
	}
}
