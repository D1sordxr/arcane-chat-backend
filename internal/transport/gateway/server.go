package gateway

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/D1sordxr/packages/httpserver"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/cookie"
	httpCfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/ratelimit"
)

type Registrar func(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error

type Options struct {
	AllowedOrigins []string
	Cookie         cookie.Config
	AuthRateLimit  ratelimit.Config
}

type Server struct {
	log     *slog.Logger
	handler http.Handler
	server  *httpserver.Server
}

func NewServer(
	ctx context.Context,
	log *slog.Logger,
	cfg *httpCfg.Config,
	opts Options,
	conn *grpc.ClientConn,
	registrars ...Registrar,
) (*Server, error) {
	mux := newMux(opts.Cookie)

	if err := mux.HandlePath(http.MethodGet, "/healthz", health); err != nil {
		return nil, err
	}

	for _, register := range registrars {
		if err := register(ctx, mux, conn); err != nil {
			log.Error("Failed to register gateway handler", "error", err.Error())

			return nil, err
		}
	}

	var handler http.Handler = mux
	if opts.AuthRateLimit.Enabled() {
		handler = withAuthRateLimit(handler, opts.AuthRateLimit, log)
	}
	handler = withLogging(withCORS(handler, opts.AllowedOrigins), log)

	return &Server{
		log:     log,
		handler: handler,
		server: httpserver.New(httpserver.Config{
			Addr:              ":" + cfg.Port,
			ReadHeaderTimeout: cfg.Timeout,
			ReadTimeout:       cfg.Timeout,
			WriteTimeout:      cfg.Timeout,
			IdleTimeout:       cfg.IdleTimeout,
			ShutdownTimeout:   cfg.ShutdownTimeout,
		}, handler),
	}, nil
}

func (s *Server) Start(ctx context.Context) error {
	s.log.Info("Starting HTTP gateway")

	if err := s.server.Start(ctx); err != nil {
		s.log.Error("HTTP gateway stopped with error", "error", err.Error())

		return err
	}

	s.log.Info("HTTP gateway closed gracefully")

	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("Shutting down HTTP gateway")

	if err := s.server.Shutdown(ctx); err != nil {
		s.log.Error("Failed to shutdown HTTP gateway", "error", err.Error())

		return err
	}

	s.log.Info("HTTP gateway shutdown complete")

	return nil
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func health(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
	w.WriteHeader(http.StatusOK)
}
