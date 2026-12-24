package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
)

type ChatStore struct {
	executor exec.Executor
}

func NewChatStore(executor exec.Executor) *ChatStore {
	return &ChatStore{executor: executor}
}

func (s *ChatStore) Create(ctx context.Context, chatID uuid.UUID, chatName string) error {
	const op = "postgres.ChatStore.Create"

	const query = `INSERT INTO chats (id, chat_name) VALUES ($1, $2)`

	conn, err := s.executor.GetTxExecutor(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	if _, err = conn.Exec(ctx, query, chatID, chatName); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *ChatStore) AddMembers(ctx context.Context, chatID uuid.UUID, memberIDs []uuid.UUID) error {
	const op = "postgres.ChatStore.AddMembers"

	const query = `
		INSERT INTO user_chats (chat_id, user_id)
		SELECT $1, unnest($2::uuid[])
		ON CONFLICT DO NOTHING`

	conn, err := s.executor.GetTxExecutor(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	if _, err = conn.Exec(ctx, query, chatID, memberIDs); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *ChatStore) AddMember(ctx context.Context, chatID uuid.UUID, memberID uuid.UUID) error {
	const op = "postgres.ChatStore.AddMember"

	const query = `INSERT INTO user_chats (user_id, chat_id) VALUES ($1, $2)`

	if _, err := s.executor.GetExecutor(ctx).Exec(ctx, query, memberID, chatID); err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == uniqueViolationCode {
			return fmt.Errorf("%s: %w", op, domainChat.ErrMemberExists)
		}
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *ChatStore) IsMember(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (bool, error) {
	const op = "postgres.ChatStore.IsMember"

	const query = `SELECT 1 FROM user_chats WHERE chat_id = $1 AND user_id = $2 LIMIT 1`

	var exists int
	if err := s.executor.GetExecutor(ctx).QueryRow(ctx, query, chatID, userID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("%s: %w", op, err)
	}

	return true, nil
}

func (s *ChatStore) Previews(ctx context.Context, userID uuid.UUID) ([]domainChat.Preview, error) {
	const op = "postgres.ChatStore.Previews"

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
		WHERE uc.user_id = $1
		ORDER BY COALESCE(m.created_at, c.created_at) DESC, c.id`

	rows, err := s.executor.GetExecutor(ctx).Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var previews []domainChat.Preview
	for rows.Next() {
		var (
			cp              domainChat.Preview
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
			return nil, fmt.Errorf("%s: %w", op, err)
		}

		if msgID.Valid {
			last := domainChat.MessagePreview{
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
				last.Voice = &domainChat.VoicePreview{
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

func (s *ChatStore) BatchParticipants(ctx context.Context, chatIDs []uuid.UUID) (map[uuid.UUID][]domainChat.Participant, error) {
	const op = "postgres.ChatStore.BatchParticipants"

	const query = `
		SELECT
			uc.chat_id,
			u.id,
			u.username
		FROM users u
		JOIN user_chats uc ON u.id = uc.user_id
		WHERE uc.chat_id = ANY($1)
		ORDER BY uc.chat_id, u.username`

	rows, err := s.executor.GetExecutor(ctx).Query(ctx, query, chatIDs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	result := make(map[uuid.UUID][]domainChat.Participant)
	for rows.Next() {
		var (
			chatID      uuid.UUID
			participant domainChat.Participant
		)
		if err = rows.Scan(&chatID, &participant.UserID, &participant.Username); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		result[chatID] = append(result[chatID], participant)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return result, nil
}
