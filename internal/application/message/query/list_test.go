package query_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port/mocks"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/query"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
)

func descendingPreviews(newest int64, count int) []domainMessage.Preview {
	previews := make([]domainMessage.Preview, 0, count)
	for i := range count {
		previews = append(previews, domainMessage.Preview{ID: newest - int64(i)})
	}

	return previews
}

func TestListDeniesNonMember(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	chats := mocks.NewMockChatValidator(ctrl)
	callerID, chatID := uuid.New(), uuid.New()

	chats.EXPECT().IsMember(gomock.Any(), chatID, callerID).Return(false, nil)

	list := query.NewList(mocks.NewMockReader(ctrl), chats)

	_, err := list.Handle(t.Context(), query.ListIn{CallerID: callerID, ChatID: chatID, Limit: 10})
	if !errors.Is(err, domainChat.ErrAccessDenied) {
		t.Fatalf("err = %v, want %v", err, domainChat.ErrAccessDenied)
	}
}

func TestListReportsHasMoreOnlyWhenNextPageExists(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		stored     int
		limit      int
		wantCount  int
		wantCursor int64
		wantMore   bool
	}{
		{name: "empty", stored: 0, limit: 3, wantCount: 0, wantCursor: 0, wantMore: false},
		{name: "partial_page", stored: 2, limit: 3, wantCount: 2, wantCursor: 99, wantMore: false},
		{name: "exactly_one_page", stored: 3, limit: 3, wantCount: 3, wantCursor: 98, wantMore: false},
		{name: "one_extra", stored: 4, limit: 3, wantCount: 3, wantCursor: 98, wantMore: true},
		{name: "default_limit", stored: 101, limit: 0, wantCount: 100, wantCursor: 1, wantMore: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			chats := mocks.NewMockChatValidator(ctrl)
			reader := mocks.NewMockReader(ctrl)
			callerID, chatID := uuid.New(), uuid.New()

			chats.EXPECT().IsMember(gomock.Any(), chatID, callerID).Return(true, nil)
			reader.EXPECT().
				List(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, filter domainMessage.ReadFilter) ([]domainMessage.Preview, error) {
					return descendingPreviews(100, min(tc.stored, filter.Limit)), nil
				})

			out, err := query.NewList(reader, chats).Handle(t.Context(), query.ListIn{
				CallerID: callerID,
				ChatID:   chatID,
				Limit:    tc.limit,
			})
			if err != nil {
				t.Fatalf("Handle() err = %v", err)
			}
			if len(out.Messages) != tc.wantCount {
				t.Errorf("count = %d, want %d", len(out.Messages), tc.wantCount)
			}
			if out.NextCursor != tc.wantCursor {
				t.Errorf("next cursor = %d, want %d", out.NextCursor, tc.wantCursor)
			}
			if out.HasMore != tc.wantMore {
				t.Errorf("has more = %v, want %v", out.HasMore, tc.wantMore)
			}
		})
	}
}
