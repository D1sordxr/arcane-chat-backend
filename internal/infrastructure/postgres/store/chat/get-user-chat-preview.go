package chat

import (
	"context"
	"fmt"
	"time"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/chat/entity"
)

type GetUserChatPreviewStore struct {
	q exec.Querier
}

func NewGetUserChatPreviewStore(q exec.Querier) *GetUserChatPreviewStore {
	return &GetUserChatPreviewStore{q: q}
}

func (s *GetUserChatPreviewStore) Previews(
	ctx context.Context,
	userID uuid.UUID,
) (
	previews []entity.ChatPreview,
	err error,
) {
	const op = "chat.GetUserChatPreviewStore.Previews"

	conn := s.q.GetExecutor(ctx)
	const query = `
		SELECT
			c.id AS chat_id,
			c.chat_name AS chat_name,
			m.id AS last_message_id,
			m.message_type AS last_message_type,
			m.content AS last_message_content,
			m.user_id AS last_message_sender_id,
			m.is_edited AS last_message_is_edited,
			m.created_at AS last_message_time,
			m.object_key AS last_voice_object_key,
			m.duration_seconds AS last_voice_duration_seconds,
			m.waveform AS last_voice_waveform,
			0 AS unread_count
		FROM chats c
		JOIN user_chats uc ON c.id = uc.chat_id
		LEFT JOIN LATERAL (
			SELECT
				msg.id,
				msg.message_type,
				msg.content,
				msg.user_id,
				msg.is_edited,
				msg.created_at,
				v.object_key,
				v.duration_seconds,
				v.waveform
			FROM messages msg
			LEFT JOIN voice_messages v ON v.message_id = msg.id
			WHERE msg.chat_id = c.id
			ORDER BY msg.id DESC
			LIMIT 1
		) m ON true
		WHERE uc.user_id = $1`

	rows, err := conn.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cp              entity.ChatPreview
			msgID           pgtype.Int8
			msgType         pgtype.Text
			msgText         pgtype.Text
			msgSenderID     pgtype.UUID
			msgIsEdited     pgtype.Bool
			msgTime         pgtype.Timestamptz
			voiceObjectKey  pgtype.Text
			durationSeconds pgtype.Int4
			waveform        []byte
		)

		if err = rows.Scan(
			&cp.ChatID,
			&cp.Name,
			&msgID,
			&msgType,
			&msgText,
			&msgSenderID,
			&msgIsEdited,
			&msgTime,
			&voiceObjectKey,
			&durationSeconds,
			&waveform,
			&cp.UnreadCount,
		); err != nil {
			return nil, err
		}

		if msgID.Valid {
			last := entity.MessagePreview{
				ID:       msgID.Int64,
				Type:     msgType.String,
				Text:     msgText.String,
				IsEdited: msgIsEdited.Bool,
				SenderID: func() uuid.UUID {
					if msgSenderID.Valid {
						return msgSenderID.Bytes
					}
					return uuid.Nil
				}(),
				Timestamp: func() time.Time {
					if msgTime.Valid {
						return msgTime.Time
					}
					return time.Time{}
				}(),
			}
			if voiceObjectKey.Valid {
				last.Voice = &entity.VoicePreview{
					ObjectKey:       voiceObjectKey.String,
					DurationSeconds: int(durationSeconds.Int32),
					Waveform:        waveform,
				}
			}
			cp.LastMessage = last
		}

		previews = append(previews, cp)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return previews, nil
}

func (s *GetUserChatPreviewStore) ParticipantsForChat(
	ctx context.Context,
	chatID uuid.UUID,
) (
	ps []entity.Participant,
	err error,
) {
	const op = "chat.GetUserChatPreviewStore.ParticipantsForChat"
	query := `
        SELECT 
            u.id,
            u.username
        FROM users u
        JOIN user_chats uc ON u.id = uc.user_id
        WHERE uc.chat_id = $1
    `

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query, chatID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	for rows.Next() {
		var p entity.Participant
		if err = rows.Scan(
			&p.UserID,
			&p.Username,
		); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		ps = append(ps, p)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return ps, nil
}

func (s *GetUserChatPreviewStore) BatchParticipants(
	ctx context.Context,
	chatIDs []uuid.UUID,
) (map[uuid.UUID][]entity.Participant, error) {
	const op = "chat.GetUserChatPreviewStore.BatchParticipants"

	query := `
        SELECT 
            uc.chat_id,
            u.id,
            u.username
        FROM users u
        JOIN user_chats uc ON u.id = uc.user_id
        WHERE uc.chat_id = ANY($1)
        ORDER BY uc.chat_id, u.username
    `

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query, chatIDs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	result := make(map[uuid.UUID][]entity.Participant)
	for rows.Next() {
		var (
			chatID      uuid.UUID
			participant entity.Participant
		)
		if err = rows.Scan(
			&chatID,
			&participant.UserID,
			&participant.Username,
		); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		result[chatID] = append(result[chatID], participant)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return result, nil
}
