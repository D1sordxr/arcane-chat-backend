package grpc_test

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/grpcserver"
	grpcTransport "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc"
)

const blockMethod = "/test.Blocker/Block"

func freePort(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()

	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address %v", listener.Addr())
	}

	return strconv.Itoa(addr.Port)
}

func TestShutdownForcesStopAfterConfiguredTimeout(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	blocker := grpc.ServiceDesc{
		ServiceName: "test.Blocker",
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "Block",
			Handler: func(_ any, ctx context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				close(started)
				<-ctx.Done()

				return nil, ctx.Err()
			},
		}},
	}

	cfg := grpcserver.Config{Port: freePort(t), ShutdownTimeout: 50 * time.Millisecond}
	server := grpcTransport.NewServer(
		slog.New(slog.DiscardHandler),
		cfg,
		nil,
		func(registrar grpc.ServiceRegistrar) { registrar.RegisterService(&blocker, struct{}{}) },
	)

	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Start(t.Context()) }()

	conn, err := grpc.NewClient(
		cfg.LoopbackAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	callDone := make(chan error, 1)
	go func() {
		callDone <- conn.Invoke(t.Context(), blockMethod, &emptypb.Empty{}, &emptypb.Empty{}, grpc.WaitForReady(true))
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the blocking call")
	}

	shutdownCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	if err = server.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}
	if shutdownCtx.Err() != nil {
		t.Fatal("Shutdown() ignored the configured timeout and waited for the app deadline")
	}

	if err = <-callDone; err == nil {
		t.Error("blocked call err = nil, want an error after forced stop")
	}
	if err = <-serveDone; err != nil {
		t.Errorf("Start() err = %v, want nil", err)
	}
}
