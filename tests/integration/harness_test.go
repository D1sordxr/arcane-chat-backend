//go:build integration

package integration_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/D1sordxr/packages/postgres/tx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	goredis "github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
	"github.com/D1sordxr/arcane-chat-backend/migrations"
)

type testInfra struct {
	pool        *pgxpool.Pool
	redisClient *goredis.Client
}

var infra testInfra

func TestMain(m *testing.M) {
	code, err := runTestMain(m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "integration setup failed: %v\n", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runTestMain(m *testing.M) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgCtr, err := tcpostgres.Run(
		ctx,
		"postgres:16-alpine",
		tcpostgres.WithDatabase("arcane_chat_test"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		tcpostgres.BasicWaitStrategies(),
		tcpostgres.WithSQLDriver("pgx"),
	)
	if err != nil {
		return 1, fmt.Errorf("start postgres container: %w", err)
	}
	defer func() {
		_ = testcontainers.TerminateContainer(pgCtr)
	}()

	redisCtr, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		return 1, fmt.Errorf("start redis container: %w", err)
	}
	defer func() {
		_ = testcontainers.TerminateContainer(redisCtr)
	}()

	dsn, err := pgCtr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return 1, fmt.Errorf("postgres connection string: %w", err)
	}

	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return 1, fmt.Errorf("open sql db: %w", err)
	}
	if err = migrations.Up(sqlDB); err != nil {
		_ = sqlDB.Close()
		return 1, fmt.Errorf("apply migrations: %w", err)
	}
	_ = sqlDB.Close()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return 1, fmt.Errorf("create pgxpool: %w", err)
	}
	defer pool.Close()

	redisEndpoint, err := redisCtr.Endpoint(ctx, "")
	if err != nil {
		return 1, fmt.Errorf("redis endpoint: %w", err)
	}

	redisClient := goredis.NewClient(&goredis.Options{
		Addr: redisEndpoint,
	})
	defer func() { _ = redisClient.Close() }()

	if err = redisClient.Ping(ctx).Err(); err != nil {
		return 1, fmt.Errorf("ping redis: %w", err)
	}

	infra = testInfra{
		pool:        pool,
		redisClient: redisClient,
	}

	return m.Run(), nil
}

func resetState(t *testing.T) {
	t.Helper()

	ctx := t.Context()

	const truncateQuery = `
		TRUNCATE TABLE
			voice_messages,
			messages,
			user_chats,
			outbox,
			chats,
			users
		RESTART IDENTITY CASCADE`

	if _, err := infra.pool.Exec(ctx, truncateQuery); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	if err := infra.redisClient.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush redis: %v", err)
	}
}

func newStores() (
	tx.Manager,
	*postgres.UserStore,
	*postgres.ChatStore,
	*postgres.MessageStore,
	*postgres.OutboxStore,
) {
	dbExec := exec.NewExecutor(infra.pool)
	return tx.NewManager(dbExec),
		postgres.NewUserStore(dbExec),
		postgres.NewChatStore(dbExec),
		postgres.NewMessageStore(dbExec),
		postgres.NewOutboxStore(dbExec)
}

func mustSaveUser(t *testing.T, store *postgres.UserStore, username, email string) domainUser.User {
	t.Helper()

	addr, err := domainUser.NewEmail(email)
	if err != nil {
		t.Fatalf("NewEmail(%q): %v", email, err)
	}

	u := domainUser.NewUser(uuid.New(), username, addr, []byte("hashed-password"))
	if err = store.Save(t.Context(), u); err != nil {
		t.Fatalf("Save user %q: %v", username, err)
	}

	return u
}

func mustCreateChat(
	t *testing.T,
	txMgr tx.Manager,
	chatStore *postgres.ChatStore,
	name string,
	members ...uuid.UUID,
) uuid.UUID {
	t.Helper()

	chatID := uuid.New()
	if err := txMgr.WithTransaction(t.Context(), func(txCtx context.Context) error {
		if err := chatStore.Create(txCtx, chatID, name); err != nil {
			return err
		}
		return chatStore.AddMembers(txCtx, chatID, members)
	}); err != nil {
		t.Fatalf("create chat %q: %v", name, err)
	}

	return chatID
}
