package repositories

import (
	"context"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
)

type UserRepo struct {
	q exec.Querier
}

func NewUserRepo(q exec.Querier) *UserRepo {
	return &UserRepo{q: q}
}

func (r *UserRepo) Save(ctx context.Context, user entity.User) error {
	const op = "postgres.UserRepo.Save"

	conn := r.q.GetExecutor(ctx)
	query := `INSERT INTO users (
                  id,
                  email,
                  password,
                  username,
                  created_at,
                  updated_at
			) VALUES ($1, $2, $3, $4, $5, $6)`

	if _, err := conn.Exec(ctx, query,
		user.UserID,
		user.Email.String(),
		user.Password,
		user.Username,
		user.CreatedAt,
		user.UpdatedAt,
	); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}
