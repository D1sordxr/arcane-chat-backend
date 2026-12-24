package minio_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	cfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/minio"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/minio"
)

const listBucketsResponse = `<?xml version="1.0" encoding="UTF-8"?>` +
	`<ListAllMyBucketsResult><Owner><ID>1</ID></Owner><Buckets></Buckets></ListAllMyBucketsResult>`

func startMinIOStub(t *testing.T, handler http.HandlerFunc) *minio.Connection {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	conn, err := minio.NewConnection(
		cfg.Config{
			Endpoint:  strings.TrimPrefix(server.URL, "http://"),
			AccessKey: "test-access-key",
			SecretKey: "test-secret-key",
		},
		slog.New(slog.DiscardHandler),
		minio.WithHealthInterval(5*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewConnection() err = %v", err)
	}

	return conn
}

func TestConnectionSurvivesFailedPeriodicHealthCheck(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	recovered := make(chan struct{})

	conn := startMinIOStub(t, func(w http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 2:
			w.WriteHeader(http.StatusForbidden)
			return
		case 3:
			close(recovered)
		}

		_, _ = w.Write([]byte(listBucketsResponse))
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- conn.Start(ctx) }()

	select {
	case <-recovered:
	case err := <-done:
		t.Fatalf("Start() returned after a failed periodic check, err = %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the next health check")
	}

	cancel()
	if err := <-done; err != nil {
		t.Errorf("Start() err = %v, want nil", err)
	}
}

func TestConnectionFailsWhenUnavailableAtStartup(t *testing.T) {
	t.Parallel()

	conn := startMinIOStub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})

	if err := conn.Start(t.Context()); err == nil {
		t.Fatal("Start() err = nil, want the initial health check error")
	}
}
