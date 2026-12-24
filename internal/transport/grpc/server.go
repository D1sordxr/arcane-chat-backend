package grpc

import (
	"context"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/grpcserver"
)

type Registrar func(server grpc.ServiceRegistrar)

type Server struct {
	log             *slog.Logger
	address         string
	shutdownTimeout time.Duration
	server          *grpc.Server
}

func NewServer(
	log *slog.Logger,
	cfg grpcserver.Config,
	interceptors []grpc.UnaryServerInterceptor,
	registrars ...Registrar,
) *Server {
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(interceptors...))

	for _, register := range registrars {
		register(server)
	}

	return &Server{
		log:             log,
		address:         cfg.Address(),
		shutdownTimeout: cfg.ShutdownTimeout,
		server:          server,
	}
}

func (s *Server) Start(ctx context.Context) error {
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", s.address)
	if err != nil {
		s.log.Error("Failed to listen", "address", s.address, "error", err.Error())

		return err
	}

	s.log.Info("Starting gRPC server", "address", s.address)

	if err = s.server.Serve(listener); err != nil {
		s.log.Error("gRPC server stopped with error", "error", err.Error())

		return err
	}

	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("Shutting down gRPC server")

	if s.shutdownTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.shutdownTimeout)
		defer cancel()
	}

	stopped := make(chan struct{})
	go func() {
		s.server.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		s.log.Info("gRPC server shutdown complete")
	case <-ctx.Done():
		s.server.Stop()
		s.log.Warn("gRPC server stopped forcefully")
	}

	return nil
}
