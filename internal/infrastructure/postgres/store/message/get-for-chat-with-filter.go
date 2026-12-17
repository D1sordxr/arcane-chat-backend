package message

import (
	"context"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/jackc/pgx/v5/pgtype"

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

	const query = `
		SELECT
			m.id,
			m.user_id,
			m.message_type,
			m.content,
			m.is_edited,
			m.created_at,
			v.object_key,
			v.duration_seconds,
			v.waveform
		FROM messages m
		LEFT JOIN voice_messages v ON v.message_id = m.id
		WHERE m.chat_id = $1 AND ($2 = 0 OR m.id < $2)
		ORDER BY m.id DESC
		LIMIT $3`

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query, filter.ChatID, filter.Cursor, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	messages := make([]entity.MessageForPreview, 0, filter.Limit)
	for rows.Next() {
		var (
			message         entity.MessageForPreview
			msgType         string
			content         pgtype.Text
			voiceObjectKey  pgtype.Text
			durationSeconds pgtype.Int4
			waveform        []byte
		)
		if err = rows.Scan(
			&message.ID,
			&message.SenderID,
			&msgType,
			&content,
			&message.IsEdited,
			&message.Timestamp,
			&voiceObjectKey,
			&durationSeconds,
			&waveform,
		); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}

		message.Type = entity.Type(msgType)
		if content.Valid {
			message.Text = content.String
		}
		if voiceObjectKey.Valid {
			message.Voice = &entity.Voice{
				ObjectKey:       voiceObjectKey.String,
				DurationSeconds: int(durationSeconds.Int32),
				Waveform:        waveform,
			}
		}

		messages = append(messages, message)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return messages, nil
}
