package chat

import (
	"context"
	"errors"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type ValidatorStore struct {
	q exec.Querier
}

func NewValidatorStore(q exec.Querier) *ValidatorStore {
	return &ValidatorStore{q: q}
}

func (v *ValidatorStore) Exists(ctx context.Context, id uuid.UUID) error {
	conn := v.q.GetExecutor(ctx)
	query := `SELECT 1 FROM chats WHERE id = $1 LIMIT 1;`

	var exists int
	if err := conn.QueryRow(ctx, query, id).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("chat %s not found", id)
		}
		return fmt.Errorf("db error: %w", err)
	}

	return nil
}

func (v *ValidatorStore) IsMember(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (bool, error) {
	conn := v.q.GetExecutor(ctx)
	query := `SELECT 1 FROM user_chats WHERE chat_id = $1 AND user_id = $2 LIMIT 1;`

	var exists int
	if err := conn.QueryRow(ctx, query, chatID, userID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("db error: %w", err)
	}

	return true, nil
}
