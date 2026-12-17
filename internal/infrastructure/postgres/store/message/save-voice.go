package message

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

type SaveVoiceStore struct {
	executor exec.Executor
}

func NewSaveVoiceStore(executor exec.Executor) *SaveVoiceStore {
	return &SaveVoiceStore{executor: executor}
}

func (s *SaveVoiceStore) SaveVoice(ctx context.Context, data vo.SaveVoiceData) (entity.Message, bool, error) {
	const op = "message.SaveVoiceStore.SaveVoice"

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

	var key pgtype.UUID
	if data.IdempotencyKey != uuid.Nil {
		key = pgtype.UUID{Bytes: data.IdempotencyKey, Valid: true}
	}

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
			existing, findErr := findVoiceByIdempotencyKey(ctx, tx, data.UserID, key)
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

func findVoiceByIdempotencyKey(
	ctx context.Context,
	tx pgx.Tx,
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

	if err := tx.QueryRow(ctx, query, userID, key).Scan(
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
