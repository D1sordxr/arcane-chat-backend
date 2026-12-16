package message

import (
	"context"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/vo"
)

type GetForChatWithFilter struct {
	q exec.Querier
}

func NewGetForChatWithFilter(q exec.Querier) *GetForChatWithFilter {
	return &GetForChatWithFilter{q: q}
}

func (s *GetForChatWithFilter) List(
	ctx context.Context,
	filter vo.ReadFilter,
) ([]entity.MessageForPreview, error) {
	const op = "message.GetForChatWithFilter.List"

	query := `
        SELECT
            id, user_id, content, created_at
        FROM messages
        WHERE chat_id = $1 AND ($2 = 0 OR id < $2)
        ORDER BY id DESC
        LIMIT $3`

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query, filter.ChatID, filter.Cursor, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	messages := make([]entity.MessageForPreview, 0, filter.Limit)
	for rows.Next() {
		var message entity.MessageForPreview
		if err = rows.Scan(
			&message.ID,
			&message.SenderID,
			&message.Text,
			&message.Timestamp,
		); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}

		messages = append(messages, message)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return messages, nil
}
