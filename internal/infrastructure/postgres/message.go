package postgres

import (
	"context"
	"errors"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/vo"
)

type MessageStore struct {
	executor exec.Executor
}

func NewMessageStore(executor exec.Executor) *MessageStore {
	return &MessageStore{executor: executor}
}

func (s *MessageStore) Save(ctx context.Context, message entity.Message) (entity.Message, bool, error) {
	const op = "postgres.MessageStore.Save"

	const insertQuery = `
		INSERT INTO messages (
			user_id,
			chat_id,
			content,
			idempotency_key
		) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id, created_at`

	key := nullableUUID(message.IdempotencyKey)

	saved := message
	saved.Type = entity.TypeText

	conn := s.executor.GetExecutor(ctx)
	err := conn.QueryRow(ctx, insertQuery,
		message.UserID,
		message.ChatID,
		message.Content,
		key,
	).Scan(&saved.ID, &saved.Timestamp)
	if err == nil {
		return saved, true, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) || !key.Valid {
		return entity.Message{}, false, fmt.Errorf("%s: %w", op, err)
	}

	existing, err := findMessageByIdempotencyKey(ctx, conn, message.UserID, key)
	if err != nil {
		return entity.Message{}, false, fmt.Errorf("%s: %w", op, err)
	}

	return existing, false, nil
}

func (s *MessageStore) SaveVoice(ctx context.Context, data vo.SaveVoiceData) (entity.Message, bool, error) {
	const op = "postgres.MessageStore.SaveVoice"

	tx, err := s.executor.GetTxExecutor(ctx)
	if err != nil {
		return entity.Message{}, false, fmt.Errorf("%s: %w", op, err)
	}

	const messageQuery = `
		INSERT INTO messages (
			user_id,
			chat_id,
			message_type,
			idempotency_key
		) VALUES ($1, $2, 'voice', $3)
		ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id, created_at`

	key := nullableUUID(data.IdempotencyKey)

	saved := entity.Message{
		UserID:         data.UserID,
		ChatID:         data.ChatID,
		Type:           entity.TypeVoice,
		IdempotencyKey: data.IdempotencyKey,
		Voice: &entity.Voice{
			ObjectKey:       data.ObjectKey,
			DurationSeconds: data.DurationSeconds,
			Waveform:        data.Waveform,
		},
	}

	err = tx.QueryRow(ctx, messageQuery, data.UserID, data.ChatID, key).Scan(
		&saved.ID,
		&saved.Timestamp,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) && key.Valid {
			existing, findErr := findMessageByIdempotencyKey(ctx, tx, data.UserID, key)
			if findErr != nil {
				return entity.Message{}, false, fmt.Errorf("%s: find existing: %w", op, findErr)
			}
			return existing, false, nil
		}

		return entity.Message{}, false, fmt.Errorf("%s: insert message: %w", op, err)
	}

	const voiceQuery = `
		INSERT INTO voice_messages (
			message_id,
			object_key,
			duration_seconds,
			waveform
		) VALUES ($1, $2, $3, $4)`

	if _, err = tx.Exec(
		ctx,
		voiceQuery,
		saved.ID,
		data.ObjectKey,
		data.DurationSeconds,
		data.Waveform,
	); err != nil {
		return entity.Message{}, false, fmt.Errorf("%s: insert voice message: %w", op, err)
	}

	return saved, true, nil
}

func (s *MessageStore) List(ctx context.Context, filter vo.ReadFilter) ([]entity.MessageForPreview, error) {
	const op = "postgres.MessageStore.List"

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

	rows, err := s.executor.GetExecutor(ctx).Query(ctx, query, filter.ChatID, filter.Cursor, filter.Limit)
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

type queryRowExecutor interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func findMessageByIdempotencyKey(
	ctx context.Context,
	conn queryRowExecutor,
	userID uuid.UUID,
	key pgtype.UUID,
) (entity.Message, error) {
	const query = `
		SELECT
			m.id,
			m.user_id,
			m.chat_id,
			m.message_type,
			m.content,
			m.is_edited,
			m.created_at,
			v.object_key,
			v.duration_seconds,
			v.waveform
		FROM messages m
		LEFT JOIN voice_messages v ON v.message_id = m.id
		WHERE m.user_id = $1 AND m.idempotency_key = $2`

	var (
		msg             entity.Message
		msgType         string
		content         pgtype.Text
		voiceObjectKey  pgtype.Text
		durationSeconds pgtype.Int4
		waveform        []byte
	)

	if err := conn.QueryRow(ctx, query, userID, key).Scan(
		&msg.ID,
		&msg.UserID,
		&msg.ChatID,
		&msgType,
		&content,
		&msg.IsEdited,
		&msg.Timestamp,
		&voiceObjectKey,
		&durationSeconds,
		&waveform,
	); err != nil {
		return entity.Message{}, err
	}

	msg.Type = entity.Type(msgType)
	if content.Valid {
		msg.Content = content.String
	}
	if voiceObjectKey.Valid {
		msg.Voice = &entity.Voice{
			ObjectKey:       voiceObjectKey.String,
			DurationSeconds: int(durationSeconds.Int32),
			Waveform:        waveform,
		}
	}

	return msg, nil
}

func nullableUUID(id uuid.UUID) pgtype.UUID {
	if id == uuid.Nil {
		return pgtype.UUID{}
	}

	return pgtype.UUID{Bytes: id, Valid: true}
}
