package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	pkgapp "github.com/D1sordxr/packages/app"
	"github.com/D1sordxr/packages/httpserver"
	logging "github.com/D1sordxr/packages/log"
	pkgredis "github.com/D1sordxr/packages/redis"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/apiclient"
	wsServer "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/apps/wsserver"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	wsTransport "github.com/D1sordxr/arcane-chat-backend/internal/transport/ws"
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

	grpcConn, err := grpc.NewClient(
		cfg.APIAddress,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		_ = redisClient.Close()
		log.Error("Failed to dial api gRPC server", "address", cfg.APIAddress, "error", err.Error())
		return err
	}
	defer func() { _ = grpcConn.Close() }()

	apiClient := apiclient.New(grpcConn)
	hub := chathub.NewHub(log)

	opHandler := wsTransport.NewOperationHandler(log, apiClient)
	upgradeHandler := wsTransport.NewUpgradeHandler(
		log,
		jwt.NewTokenParser(log, cfg.JWT.SecretKey),
		apiClient,
		hub,
		opHandler,
		wsTransport.Options{
			CookieName:     cfg.Cookie.Name,
			AllowedOrigins: cfg.AllowedOrigins,
			GRPCTimeout:    cfg.GRPCTimeout,
			ConnOptions: chathub.ConnOptions{
				OpTimeout: cfg.GRPCTimeout,
			},
		},
	)

	fanout := stream.NewConsumer(
		log,
		redisClient,
		cfg.Stream.Name,
		wsTransport.NewFanoutHandler(log, hub),
		stream.ConsumerOptions{
			Block: cfg.StreamBlock,
		},
	)

	server := httpserver.New(httpserver.Config{
		Addr:              ":" + cfg.HTTPServer.Port,
		ReadHeaderTimeout: cfg.HTTPServer.Timeout,
		IdleTimeout:       cfg.HTTPServer.IdleTimeout,
		ShutdownTimeout:   cfg.HTTPServer.ShutdownTimeout,
	}, wsTransport.NewMux(upgradeHandler))

	app := pkgapp.New(
		log,
		pkgredis.NewClientComponent(redisClient, log, 0),
		hub,
		fanout,
		server,
	)

	if err = app.Run(ctx); err != nil {
		log.Error("App exited with error", "error", err.Error())
		return err
	}

	return nil
}
