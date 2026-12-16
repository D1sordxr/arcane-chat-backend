package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	logging "github.com/D1sordxr/packages/log"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox/useCases/process"
	"github.com/D1sordxr/arcane-chat-backend/internal/bootstrap"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/filters"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
	config "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/outboxprocessor"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/kafka"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/executor"
	outboxStores "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/store/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/worker"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/worker/outbox"
)

const outboxBatchLimit = 10

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.NewConfig()
	if err != nil {
		slog.Error("Failed to load config", "error", err.Error())
		os.Exit(1)
	}

	log, err := logging.New(cfg.Log, os.Stdout)
	if err != nil {
		slog.Error("Failed to build logger", "error", err.Error())
		os.Exit(1)
	}

	pool := postgres.NewPool(ctx, &cfg.Storage)
	txManager := executor.NewTransactionManager(pool)
	producer := kafka.NewProducer(&cfg.MessageBroker)

	processUC := process.NewUseCase(
		outboxStores.NewStore(txManager),
		txManager,
		producer,
	)

	processHandler := outbox.NewHandler(log, processUC, filters.GetOutbox{
		EntityName: vo.MessageEntity,
		Status:     vo.StatusPending,
		Limit:      outboxBatchLimit,
	})

	app := bootstrap.NewApp(
		log,
		pool,
		producer,
		worker.NewWorker(log, processHandler),
	)

	if err := app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		os.Exit(1)
	}
}
