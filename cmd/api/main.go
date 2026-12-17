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
	jwtUser "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio/services/bucket"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio/services/upload"
	repos "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/repositories"
	chatStore "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/store/chat"
	messageStore "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/store/message"
	userStore "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres/store/user"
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

	dbExec := exec.NewExecutor(pool)
	txManager := tx.NewManager(dbExec)
	minioConn := minio.NewConnection(cfg.MinIO)

	userUseCase := userApp.NewUseCaseWithTracing(userApp.NewUseCase(
		repos.NewUserRepo(dbExec),
		userStore.NewProviderStore(dbExec),
		userStore.NewGetStore(dbExec),
		userStore.NewGetChatIDsStore(dbExec),
		jwtUser.NewTokenCreator(cfg.JWT.SecretKey),
	))

	outboxRepo := repos.NewOutboxRepo(dbExec)

	chatUseCase := chatApp.NewUseCaseWithTracing(chatApp.NewUseCase(
		chatStore.NewCreateWithMembersStore(dbExec),
		chatStore.NewValidatorStore(dbExec),
		userStore.NewValidatorStore(dbExec),
		chatStore.NewGetUserChatPreviewStore(dbExec),
		outboxRepo,
		txManager,
	))

	messageUseCase := messageApp.NewUseCaseWithTracing(messageApp.NewUseCase(
		repos.NewMessageRepo(dbExec),
		messageStore.NewSaveVoiceStore(dbExec),
		outboxRepo,
		messageStore.NewGetForChatWithFilter(dbExec),
		upload.NewService(minioConn.Client, bucket.Voices.String()),
		chatStore.NewValidatorStore(dbExec),
		txManager,
	))

	users := userHandler.NewHandlerWithTracing(userHandler.NewHandler(userUseCase))
	chats := chatHandler.NewHandlerWithTracing(chatHandler.NewHandler(chatUseCase))
	messages := messageHandler.NewHandlerWithTracing(messageHandler.NewHandler(messageUseCase))

	grpcLogger := interceptor.NewLogger(log)
	grpcErrors := interceptor.NewError(log)
	auth := interceptor.NewAuth(
		jwtUser.NewTokenParser(log, cfg.JWT.SecretKey),
		interceptor.PublicMethods...,
	)

	grpcServer := grpcTransport.NewServer(
		log,
		cfg.GRPCServer,
		[]grpc.UnaryServerInterceptor{grpcLogger.Unary(), grpcErrors.Unary(), auth.Unary()},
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
