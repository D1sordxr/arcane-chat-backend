package postgres

import (
	"context"
	"errors"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

const uniqueViolationCode = "23505"

type UserStore struct {
	q exec.Querier
}

func NewUserStore(q exec.Querier) *UserStore {
	return &UserStore{q: q}
}

func (s *UserStore) Save(ctx context.Context, user domainUser.User) error {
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
			return fmt.Errorf("%s: %w", op, domainUser.ErrAlreadyExists)
		}
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *UserStore) Search(ctx context.Context, filter domainUser.SearchFilter) ([]domainUser.Summary, error) {
	const op = "postgres.UserStore.Search"

	const query = `
		SELECT id, username
		FROM users
		WHERE (strpos(lower(username), lower($1)) > 0 OR email = lower($1))
			AND (lower(username), id) > (lower($2), $3)
		ORDER BY lower(username), id
		LIMIT $4`

	rows, err := s.q.GetExecutor(ctx).Query(
		ctx,
		query,
		filter.Query,
		filter.Cursor.Username,
		filter.Cursor.UserID,
		filter.Limit,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	users := make([]domainUser.Summary, 0, filter.Limit)
	for rows.Next() {
		var user domainUser.Summary
		if err = rows.Scan(&user.UserID, &user.Username); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}

		users = append(users, user)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return users, nil
}

func (s *UserStore) ByID(ctx context.Context, userID uuid.UUID) (domainUser.User, error) {
	const op = "postgres.UserStore.ByID"

	const query = `
		SELECT
			id, email, password, username, created_at, updated_at
		FROM users
		WHERE id = $1`

	user, err := scanUser(s.q.GetExecutor(ctx).QueryRow(ctx, query, userID))

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domainUser.User{}, fmt.Errorf("%s: %w", op, domainUser.ErrDoesNotExist)
	case err != nil:
		return domainUser.User{}, fmt.Errorf("%s: %w", op, err)
	default:
		return user, nil
	}
}

func (s *UserStore) ByEmail(ctx context.Context, email string) (domainUser.User, error) {
	const op = "postgres.UserStore.ByEmail"

	const query = `
		SELECT
			id, email, password, username, created_at, updated_at
		FROM users
		WHERE email = $1`

	user, err := scanUser(s.q.GetExecutor(ctx).QueryRow(ctx, query, email))

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domainUser.User{}, fmt.Errorf("%s: %w", op, domainUser.ErrDoesNotExist)
	case err != nil:
		return domainUser.User{}, fmt.Errorf("%s: %w", op, err)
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
		return fmt.Errorf("%w: %s", domainUser.ErrDoesNotExist, userID)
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
			op, domainUser.ErrNotAllExist, len(userIDs), count,
		)
	}

	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (domainUser.User, error) {
	var (
		user  domainUser.User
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
		return domainUser.User{}, err
	}

	user.Email = domainUser.Email(email)

	return user, nil
}
