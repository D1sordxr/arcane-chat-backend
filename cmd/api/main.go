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
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	chatApp "github.com/D1sordxr/arcane-chat-backend/internal/application/chat"
	messageApp "github.com/D1sordxr/arcane-chat-backend/internal/application/message"
	userApp "github.com/D1sordxr/arcane-chat-backend/internal/application/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/api"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/gateway"
	grpcTransport "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc"
	chatHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/chat"
	messageHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/message"
	userHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/interceptor"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := api.NewConfig()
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

	minioConn, err := minio.NewConnection(cfg.MinIO, log)
	if err != nil {
		pool.Close()
		log.Error("Failed to create minio client", "error", err.Error())
		return err
	}

	minioSigner, err := minio.NewSigner(cfg.MinIO)
	if err != nil {
		pool.Close()
		log.Error("Failed to create minio signer", "error", err.Error())
		return err
	}

	dbExec := exec.NewExecutor(pool)
	txManager := tx.NewManager(dbExec)

	userStore := postgres.NewUserStore(dbExec)
	chatStore := postgres.NewChatStore(dbExec)
	messageStore := postgres.NewMessageStore(dbExec)
	outboxStore := postgres.NewOutboxStore(dbExec)

	userUseCase := userApp.NewUseCaseWithTracing(userApp.NewUseCase(
		userStore,
		userStore,
		userStore,
		userStore,
		jwt.NewTokenCreator(cfg.JWT.SecretKey, cfg.Cookie.TTL),
	))

	chatUseCase := chatApp.NewUseCaseWithTracing(chatApp.NewUseCase(
		chatStore,
		chatStore,
		userStore,
		chatStore,
		outboxStore,
		txManager,
	))

	messageUseCase := messageApp.NewUseCaseWithTracing(messageApp.NewUseCase(
		messageStore,
		messageStore,
		outboxStore,
		messageStore,
		minio.NewUploadService(minioSigner, minio.BucketVoices),
		chatStore,
		txManager,
	))

	users := userHandler.NewHandler(userUseCase)
	chats := chatHandler.NewHandler(chatUseCase)
	messages := messageHandler.NewHandler(messageUseCase)

	grpcLogger := interceptor.NewLogger(log)
	grpcRecovery := interceptor.NewRecovery(log)
	grpcErrors := interceptor.NewError(log)
	auth := interceptor.NewAuth(
		jwt.NewTokenParser(log, cfg.JWT.SecretKey),
		interceptor.PublicMethods...,
	)

	grpcServer := grpcTransport.NewServer(
		log,
		cfg.GRPCServer,
		[]grpc.UnaryServerInterceptor{
			grpcLogger.Unary(),
			grpcRecovery.Unary(),
			grpcErrors.Unary(),
			auth.Unary(),
		},
		func(server grpc.ServiceRegistrar) { v1.RegisterUserServiceServer(server, users) },
		func(server grpc.ServiceRegistrar) { v1.RegisterChatServiceServer(server, chats) },
		func(server grpc.ServiceRegistrar) { v1.RegisterMessageServiceServer(server, messages) },
	)

	conn, err := grpc.NewClient(
		cfg.GRPCServer.LoopbackAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		pool.Close()
		log.Error("Failed to dial gRPC server", "error", err.Error())
		return err
	}
	defer func() { _ = conn.Close() }()

	httpGateway, err := gateway.NewServer(
		ctx,
		log,
		&cfg.HTTPServer,
		gateway.Options{
			AllowedOrigins: cfg.AllowedOrigins,
			Cookie:         cfg.Cookie,
			AuthRateLimit:  cfg.AuthRateLimit,
		},
		conn,
		v1.RegisterUserServiceHandler,
		v1.RegisterChatServiceHandler,
		v1.RegisterMessageServiceHandler,
	)
	if err != nil {
		pool.Close()
		log.Error("Failed to build HTTP gateway", "error", err.Error())
		return err
	}

	app := pkgapp.New(
		log,
		pkgpostgres.NewPoolComponent(pool, log, 0),
		minioConn,
		grpcServer,
		httpGateway,
	)

	if err = app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		return err
	}

	return nil
}
