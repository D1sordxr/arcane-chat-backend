package repositories

import (
	"context"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/message/entity"
)

type MessageRepo struct {
	q exec.Querier
}

func NewMessageRepo(q exec.Querier) *MessageRepo {
	return &MessageRepo{q: q}
}

func (r *MessageRepo) Save(ctx context.Context, message entity.Message) (entity.Message, error) {
	const op = "repositories.MessageRepo.Save"

	query := `
		INSERT INTO messages (
			user_id,
			chat_id,
			content
		) VALUES ($1, $2, $3)
		RETURNING id, created_at`

	saved := message

	if err := r.q.GetExecutor(ctx).QueryRow(ctx, query,
		message.UserID,
		message.ChatID,
		message.Content,
	).Scan(&saved.ID, &saved.Timestamp); err != nil {
		return entity.Message{}, fmt.Errorf("%s: %w", op, err)
	}

	return saved, nil
}
