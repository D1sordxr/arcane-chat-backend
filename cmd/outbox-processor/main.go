package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	pkgapp "github.com/D1sordxr/packages/app"
	logging "github.com/D1sordxr/packages/log"
	pkgpostgres "github.com/D1sordxr/packages/postgres"
	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/D1sordxr/packages/postgres/tx"
	pkgredis "github.com/D1sordxr/packages/redis"

	outboxApp "github.com/D1sordxr/arcane-chat-backend/internal/application/outbox"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	config "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/outboxprocessor"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.NewConfig()
	if err != nil {
		slog.Error("Failed to load config", "error", err.Error())
		return err
	}

	log, err := logging.New(cfg.Log, os.Stdout)
	if err != nil {
		slog.Error("Failed to build logger", "error", err.Error())
		return err
	}

	pool, err := pkgpostgres.NewPool(ctx, &cfg.Storage)
	if err != nil {
		log.Error("Failed to connect to postgres", "error", err.Error())
		return err
	}

	redisClient, err := pkgredis.NewClient(ctx, &cfg.Redis)
	if err != nil {
		pool.Close()
		log.Error("Failed to connect to redis", "error", err.Error())
		return err
	}

	dbExec := exec.NewExecutor(pool)
	txManager := tx.NewManager(dbExec)

	outboxStore := postgres.NewOutboxStore(dbExec)
	publisher := stream.NewOutboxPublisher(redisClient, cfg.Stream.Name, cfg.Stream.MaxLen)
	processor := outboxApp.NewProcessor(
		outboxStore,
		txManager,
		publisher,
		[]domainOutbox.EntityName{domainOutbox.EntityMessage, domainOutbox.EntityChatMemberAdded},
		cfg.BatchSize,
	)
	listener := postgres.NewOutboxListener(pool, log, postgres.OutboxNotifyChannel)
	relay := outboxApp.NewRelay(
		log,
		processor,
		cfg.BatchSize,
		cfg.PollInterval,
		cfg.BatchTimeout,
		outboxApp.WithNotifier(listener),
	)

	components := []pkgapp.Component{
		pkgpostgres.NewPoolComponent(pool, log, 0),
		pkgredis.NewClientComponent(redisClient, log, 0),
		relay,
	}
	if cfg.CleanupRetention > 0 {
		cleaner := outboxApp.NewCleaner(
			log,
			outboxStore,
			cfg.CleanupRetention,
			cfg.CleanupInterval,
			cfg.CleanupBatchSize,
			cfg.BatchTimeout,
		)
		components = append(components, cleaner)
	}

	app := pkgapp.New(log, components...)

	if err = app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		return err
	}

	return nil
}
