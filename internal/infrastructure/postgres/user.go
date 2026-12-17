package postgres

import (
	"context"
	"errors"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
	userErrors "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/errors"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/vo"
)

const uniqueViolationCode = "23505"

type UserStore struct {
	q exec.Querier
}

func NewUserStore(q exec.Querier) *UserStore {
	return &UserStore{q: q}
}

func (s *UserStore) Save(ctx context.Context, user entity.User) error {
	const op = "postgres.UserStore.Save"

	const query = `
		INSERT INTO users (
			id,
			email,
			password,
			username,
			created_at,
			updated_at
		) VALUES ($1, $2, $3, $4, $5, $6)`

	if _, err := s.q.GetExecutor(ctx).Exec(
		ctx,
		query,
		user.UserID,
		user.Email.String(),
		user.Password,
		user.Username,
		user.CreatedAt,
		user.UpdatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			return fmt.Errorf("%s: %w", op, userErrors.ErrUserAlreadyExists)
		}
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *UserStore) All(ctx context.Context) ([]entity.User, error) {
	const op = "postgres.UserStore.All"

	const query = `
		SELECT
			id, email, password, username, created_at, updated_at
		FROM users
		ORDER BY username`

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var users []entity.User
	for rows.Next() {
		user, scanErr := scanUser(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("%s: %w", op, scanErr)
		}

		users = append(users, user)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return users, nil
}

func (s *UserStore) ByID(ctx context.Context, userID uuid.UUID) (entity.User, error) {
	const op = "postgres.UserStore.ByID"

	const query = `
		SELECT
			id, email, password, username, created_at, updated_at
		FROM users
		WHERE id = $1`

	user, err := scanUser(s.q.GetExecutor(ctx).QueryRow(ctx, query, userID))

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return entity.User{}, fmt.Errorf("%s: %w", op, userErrors.ErrUserDoesNotExist)
	case err != nil:
		return entity.User{}, fmt.Errorf("%s: %w", op, err)
	default:
		return user, nil
	}
}

func (s *UserStore) ByEmail(ctx context.Context, email string) (entity.User, error) {
	const op = "postgres.UserStore.ByEmail"

	const query = `
		SELECT
			id, email, password, username, created_at, updated_at
		FROM users
		WHERE email = $1`

	user, err := scanUser(s.q.GetExecutor(ctx).QueryRow(ctx, query, email))

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return entity.User{}, fmt.Errorf("%s: %w", op, userErrors.ErrUserDoesNotExist)
	case err != nil:
		return entity.User{}, fmt.Errorf("%s: %w", op, err)
	default:
		return user, nil
	}
}

func (s *UserStore) ChatIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	const op = "postgres.UserStore.ChatIDs"

	const query = `SELECT chat_id FROM user_chats WHERE user_id = $1`

	rows, err := s.q.GetExecutor(ctx).Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	chatIDs := make([]uuid.UUID, 0, 10)
	for rows.Next() {
		var chatID uuid.UUID
		if err = rows.Scan(&chatID); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}

		chatIDs = append(chatIDs, chatID)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return chatIDs, nil
}

func (s *UserStore) ValidateByID(ctx context.Context, userID uuid.UUID) error {
	const op = "postgres.UserStore.ValidateByID"

	const query = `SELECT 1 FROM users WHERE id = $1`

	var ok int
	err := s.q.GetExecutor(ctx).QueryRow(ctx, query, userID).Scan(&ok)

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("%w: %s", userErrors.ErrUserDoesNotExist, userID)
	case err != nil:
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *UserStore) ValidateMultiple(ctx context.Context, userIDs []uuid.UUID) error {
	const op = "postgres.UserStore.ValidateMultiple"

	const query = `SELECT COUNT(*) FROM users WHERE id = ANY($1)`

	var count int
	err := s.q.GetExecutor(ctx).QueryRow(ctx, query, userIDs).Scan(&count)

	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", op, err)
	case count != len(userIDs):
		return fmt.Errorf("%s: %w: expected %d, found %d",
			op, userErrors.ErrNotAllUsersExist, len(userIDs), count,
		)
	}

	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (entity.User, error) {
	var (
		user  entity.User
		email string
	)

	if err := row.Scan(
		&user.UserID,
		&email,
		&user.Password,
		&user.Username,
		&user.CreatedAt,
		&user.UpdatedAt,
	); err != nil {
		return entity.User{}, err
	}

	user.Email = vo.Email(email)

	return user, nil
}
