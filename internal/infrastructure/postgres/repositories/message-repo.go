package repositories

import (
	"context"
	"errors"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
)

type MessageRepo struct {
	q exec.Querier
}

func NewMessageRepo(q exec.Querier) *MessageRepo {
	return &MessageRepo{q: q}
}

func (r *MessageRepo) Save(ctx context.Context, message entity.Message) (entity.Message, bool, error) {
	const op = "repositories.MessageRepo.Save"

	const insertQuery = `
		INSERT INTO messages (
			user_id,
			chat_id,
			content,
			idempotency_key
		) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id, created_at`

	var key pgtype.UUID
	if message.IdempotencyKey != uuid.Nil {
		key = pgtype.UUID{Bytes: message.IdempotencyKey, Valid: true}
	}

	saved := message
	saved.Type = entity.TypeText

	conn := r.q.GetExecutor(ctx)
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

	existing, err := r.findByIdempotencyKey(ctx, conn, message.UserID, key)
	if err != nil {
		return entity.Message{}, false, fmt.Errorf("%s: %w", op, err)
	}

	return existing, false, nil
}

func (r *MessageRepo) findByIdempotencyKey(
	ctx context.Context,
	conn exec.QueryExecutor,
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
