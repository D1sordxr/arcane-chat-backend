package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	pkgapp "github.com/D1sordxr/packages/app"
	logging "github.com/D1sordxr/packages/log"
	pkgredis "github.com/D1sordxr/packages/redis"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/useCases/broadcast"
	wsServer "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/wsserver"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	streamNames "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream/names"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/transport"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/transport/sendMessage"
	ginServer "github.com/D1sordxr/arcane-chat-backend/internal/transport/httpgin"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/httpgin/handler/ws"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/httpgin/middleware"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := wsServer.NewConfig()
	if err != nil {
		slog.Error("Failed to load config", "error", err.Error())
		return err
	}

	log, err := logging.New(cfg.Log, os.Stdout)
	if err != nil {
		slog.Error("Failed to build logger", "error", err.Error())
		return err
	}

	redisClient, err := pkgredis.NewClient(ctx, &cfg.Redis)
	if err != nil {
		log.Error("Failed to connect to redis", "error", err.Error())
		return err
	}

	redisStreamPub := stream.NewPublisherImpl(redisClient, streamNames.SentMessage.String())

	wsClientStore := chathub.NewInMemoryClientStoreImpl()
	wsClientManager := chathub.NewClientManagerV2(log, wsClientStore)

	messageBroadcastWithPubUC := broadcast.NewMessageBroadcastWithPubImpl(
		log,
		redisStreamPub,
		wsClientManager,
	)
	wsSendMsgOpHandler := sendMessage.New(messageBroadcastWithPubUC)
	wsClientManager.MustSetOperationHandler(transport.NewOperationHandler(log, wsSendMsgOpHandler))

	server := ginServer.NewServer(
		log,
		&cfg.HTTPServer,
		ws.NewUpgradeHandler(wsClientManager, middleware.NewAuthAsClient()),
		ws.NewBroadcastHandler(wsClientManager),
		ws.NewHealthHandler(),
	)

	app := pkgapp.New(
		log,
		pkgredis.NewClientComponent(redisClient, log, 0),
		wsClientManager,
		server,
	)

	if err = app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		return err
	}

	return nil
}
