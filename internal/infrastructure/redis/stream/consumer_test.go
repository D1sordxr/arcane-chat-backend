package stream_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
)

type eventHandlerFunc func(ctx context.Context, event stream.Event) error

func (f eventHandlerFunc) HandleEvent(ctx context.Context, event stream.Event) error {
	return f(ctx, event)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func respBulk(s string) string {
	return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s)
}

func respStreamEntry(id string, kv ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*2\r\n%s*%d\r\n", respBulk(id), len(kv))
	for _, v := range kv {
		b.WriteString(respBulk(v))
	}
	return b.String()
}

func respXRead(streamName string, entries ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*1\r\n*2\r\n%s*%d\r\n", respBulk(streamName), len(entries))
	for _, entry := range entries {
		b.WriteString(entry)
	}
	return b.String()
}

func assertEvent(t *testing.T, got stream.Event, wantStreamID, wantOutboxID, wantEntity, wantPayload string) {
	t.Helper()

	if got.StreamID != wantStreamID {
		t.Errorf("StreamID = %q, want %q", got.StreamID, wantStreamID)
	}
	if got.OutboxID != wantOutboxID {
		t.Errorf("OutboxID = %q, want %q", got.OutboxID, wantOutboxID)
	}
	if got.Entity != wantEntity {
		t.Errorf("Entity = %q, want %q", got.Entity, wantEntity)
	}
	if string(got.Payload) != wantPayload {
		t.Errorf("Payload = %q, want %q", string(got.Payload), wantPayload)
	}
}

func TestConsumerResolvesTailAndReadsIncrementally(t *testing.T) {
	t.Parallel()

	var xreadCount atomic.Int32
	var mu sync.Mutex
	var xreadCursors []string

	srv := startFakeRedis(t, func(cmd []string) string {
		switch strings.ToUpper(cmd[0]) {
		case "XREVRANGE":
			return "*1\r\n" + respStreamEntry("1700000000000-5", "id", "old")
		case "XREAD":
			mu.Lock()
			xreadCursors = append(xreadCursors, cmd[len(cmd)-1])
			mu.Unlock()

			switch xreadCount.Add(1) {
			case 1:
				return "*-1\r\n"
			case 2:
				return respXRead("chat:events",
					respStreamEntry("1700000000000-6",
						stream.FieldID, "outbox-1",
						stream.FieldEntity, "message",
						stream.FieldPayload, `{"id":1}`,
					),
					respStreamEntry("1700000000000-7",
						stream.FieldID, "outbox-2",
						stream.FieldEntity, "message",
						stream.FieldPayload, `{"id":2}`,
					),
				)
			default:
				time.Sleep(20 * time.Millisecond)
				return "*-1\r\n"
			}
		default:
			return "+OK\r\n"
		}
	})

	client := newTestClient(t, srv.addr())

	var gotMu sync.Mutex
	var gotEvents []stream.Event
	receivedTwo := make(chan struct{})

	consumer := stream.NewConsumer(
		discardLogger(),
		client,
		"chat:events",
		eventHandlerFunc(func(_ context.Context, event stream.Event) error {
			gotMu.Lock()
			gotEvents = append(gotEvents, event)
			n := len(gotEvents)
			gotMu.Unlock()
			if n == 2 {
				close(receivedTwo)
			}
			return nil
		}),
		stream.ConsumerOptions{
			Block:      20 * time.Millisecond,
			Count:      50,
			RetryDelay: 10 * time.Millisecond,
		},
	)

	done := make(chan error, 1)
	go func() {
		done <- consumer.Start(context.Background())
	}()

	select {
	case <-receivedTwo:
	case <-time.After(2 * time.Second):
		_ = consumer.Shutdown(context.Background())
		t.Fatal("timed out waiting for stream events")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := consumer.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v", err)
	}

	gotMu.Lock()
	defer gotMu.Unlock()
	if len(gotEvents) != 2 {
		t.Fatalf("got %d events, want 2", len(gotEvents))
	}
	assertEvent(t, gotEvents[0], "1700000000000-6", "outbox-1", "message", `{"id":1}`)
	assertEvent(t, gotEvents[1], "1700000000000-7", "outbox-2", "message", `{"id":2}`)

	mu.Lock()
	defer mu.Unlock()
	if len(xreadCursors) < 2 || xreadCursors[0] != "1700000000000-5" || xreadCursors[1] != "1700000000000-5" {
		t.Errorf("xread cursors = %v, want initial cursor 1700000000000-5", xreadCursors)
	}
	if len(xreadCursors) >= 3 && xreadCursors[2] != "1700000000000-7" {
		t.Errorf("xread cursor after batch = %q, want 1700000000000-7", xreadCursors[2])
	}
}

func TestConsumerEmptyStreamStartsAtZeroAndRetriesErrors(t *testing.T) {
	t.Parallel()

	var xreadCount atomic.Int32
	var mu sync.Mutex
	var cursors []string

	srv := startFakeRedis(t, func(cmd []string) string {
		switch strings.ToUpper(cmd[0]) {
		case "XREVRANGE":
			return "*0\r\n"
		case "XREAD":
			mu.Lock()
			cursors = append(cursors, cmd[len(cmd)-1])
			mu.Unlock()

			switch xreadCount.Add(1) {
			case 1:
				return "-ERR temporary failure\r\n"
			case 2:
				return respXRead("chat:events",
					respStreamEntry("1700000000001-0",
						stream.FieldID, "outbox-first",
						stream.FieldEntity, "message",
						stream.FieldPayload, `{"id":99}`,
					),
				)
			default:
				time.Sleep(20 * time.Millisecond)
				return "*-1\r\n"
			}
		default:
			return "+OK\r\n"
		}
	})

	client := newTestClient(t, srv.addr())
	received := make(chan stream.Event, 1)

	consumer := stream.NewConsumer(
		discardLogger(),
		client,
		"chat:events",
		eventHandlerFunc(func(_ context.Context, event stream.Event) error {
			received <- event
			return nil
		}),
		stream.ConsumerOptions{
			Block:      20 * time.Millisecond,
			Count:      10,
			RetryDelay: 10 * time.Millisecond,
		},
	)

	done := make(chan error, 1)
	go func() {
		done <- consumer.Start(context.Background())
	}()

	select {
	case ev := <-received:
		if ev.OutboxID != "outbox-first" {
			t.Errorf("OutboxID = %q, want outbox-first", ev.OutboxID)
		}
	case <-time.After(2 * time.Second):
		_ = consumer.Shutdown(context.Background())
		t.Fatal("timed out waiting for first event after retry")
	}

	_ = consumer.Shutdown(context.Background())
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(cursors, "0-0") {
		t.Errorf("cursors = %v, want 0-0 for empty stream", cursors)
	}
}
