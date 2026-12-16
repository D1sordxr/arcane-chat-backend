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

	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox/useCases/process"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/filters"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
	config "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/outboxprocessor"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/kafka"
	outboxStores "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/store/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/worker"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/worker/outbox"
)

const outboxBatchLimit = 10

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

	dbExec := exec.NewExecutor(pool)
	txManager := tx.NewManager(dbExec)
	producer := kafka.NewProducer(&cfg.MessageBroker)

	processUC := process.NewUseCase(
		outboxStores.NewStore(dbExec),
		txManager,
		producer,
	)

	processHandler := outbox.NewHandler(log, processUC, filters.GetOutbox{
		EntityName: vo.MessageEntity,
		Status:     vo.StatusPending,
		Limit:      outboxBatchLimit,
	})

	app := pkgapp.New(
		log,
		pkgpostgres.NewPoolComponent(pool, log, 0),
		producer,
		worker.NewWorker(log, processHandler),
	)

	if err = app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		return err
	}

	return nil
}
