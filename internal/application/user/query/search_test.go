package query_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port/mocks"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

func summaries(count int) []domainUser.Summary {
	users := make([]domainUser.Summary, 0, count)
	for i := range count {
		users = append(users, domainUser.Summary{
			UserID:   uuid.New(),
			Username: fmt.Sprintf("user_%03d", i),
		})
	}

	return users
}

func TestSearchPageBoundaries(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		stored    int
		limit     int
		wantCount int
		wantMore  bool
	}{
		{name: "empty", stored: 0, limit: 3, wantCount: 0, wantMore: false},
		{name: "partial_page", stored: 2, limit: 3, wantCount: 2, wantMore: false},
		{name: "exactly_one_page", stored: 3, limit: 3, wantCount: 3, wantMore: false},
		{name: "one_extra", stored: 4, limit: 3, wantCount: 3, wantMore: true},
		{name: "default_limit", stored: 21, limit: 0, wantCount: 20, wantMore: true},
		{name: "limit_is_capped", stored: 101, limit: 1000, wantCount: 100, wantMore: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reader := mocks.NewMockReader(gomock.NewController(t))
			stored := summaries(tc.stored)
			cursor := domainUser.SearchCursor{Username: "previous", UserID: uuid.New()}

			reader.EXPECT().
				Search(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, filter domainUser.SearchFilter) ([]domainUser.Summary, error) {
					if filter.Query != "user" || filter.Cursor != cursor {
						t.Errorf("filter = %+v, want query %q and cursor %+v", filter, "user", cursor)
					}
					return stored[:min(tc.stored, filter.Limit)], nil
				})

			out, err := query.NewSearch(reader).Handle(t.Context(), query.SearchIn{
				Query:  "user",
				Limit:  tc.limit,
				Cursor: cursor,
			})
			if err != nil {
				t.Fatalf("Handle() err = %v", err)
			}
			if len(out.Users) != tc.wantCount {
				t.Errorf("count = %d, want %d", len(out.Users), tc.wantCount)
			}
			if out.HasMore != tc.wantMore {
				t.Errorf("has more = %v, want %v", out.HasMore, tc.wantMore)
			}

			var wantCursor domainUser.SearchCursor
			if tc.wantMore {
				last := stored[tc.wantCount-1]
				wantCursor = domainUser.SearchCursor{Username: last.Username, UserID: last.UserID}
			}
			if out.NextCursor != wantCursor {
				t.Errorf("next cursor = %+v, want %+v", out.NextCursor, wantCursor)
			}
		})
	}
}

func TestSearchReturnsReaderError(t *testing.T) {
	t.Parallel()

	reader := mocks.NewMockReader(gomock.NewController(t))
	wantErr := errors.New("connection lost")
	reader.EXPECT().Search(gomock.Any(), gomock.Any()).Return(nil, wantErr)

	_, err := query.NewSearch(reader).Handle(t.Context(), query.SearchIn{Query: "user"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}
