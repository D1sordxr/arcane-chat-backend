package chathub_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type opHandlerFunc func(ctx context.Context, session chathub.Session, raw []byte) (chathub.Response, bool)

func (f opHandlerFunc) Handle(ctx context.Context, session chathub.Session, raw []byte) (chathub.Response, bool) {
	return f(ctx, session, raw)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func dialHubConn(
	t *testing.T,
	hub *chathub.Hub,
	userID string,
	chatIDs []string,
	handler chathub.OperationHandler,
	opts chathub.ConnOptions,
) *websocket.Conn {
	t.Helper()

	upgrader := websocket.Upgrader{
		CheckOrigin: func(*http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		conn := chathub.NewConn(discardLogger(), socket, userID, "tok", chatIDs, handler, opts)
		hub.ServeConn(conn)
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	return client
}

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}

	t.Fatal("timed out waiting for condition")
}

func TestHubMultiTabAndChatIsolation(t *testing.T) {
	t.Parallel()

	hub := chathub.NewHub(discardLogger())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})

	tab1 := dialHubConn(t, hub, "user-1", []string{"chat-a"}, nil, chathub.ConnOptions{})
	tab2 := dialHubConn(t, hub, "user-1", []string{"chat-a"}, nil, chathub.ConnOptions{})
	other := dialHubConn(t, hub, "user-2", []string{"chat-b"}, nil, chathub.ConnOptions{})

	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 3 && hub.ChatConnCount("chat-a") == 2 && hub.ChatConnCount("chat-b") == 1
	})

	payload := []byte(`{"operation_type":"broadcast","success":true,"data":{"content":"hi"}}`)
	hub.Broadcast("chat-a", payload)

	for _, c := range []*websocket.Conn{tab1, tab2} {
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		_, got, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read tab: %v", err)
		}
		if string(got) != string(payload) {
			t.Errorf("got %s, want %s", got, payload)
		}
	}

	_ = other.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, _, err := other.ReadMessage(); err == nil {
		t.Fatal("other chat client unexpectedly received chat-a broadcast")
	}

	_ = tab1.Close()
	waitForCondition(t, time.Second, func() bool {
		return hub.ChatConnCount("chat-a") == 1
	})

	hub.Broadcast("chat-a", payload)
	_ = tab2.SetReadDeadline(time.Now().Add(time.Second))
	if _, got, err := tab2.ReadMessage(); err != nil || string(got) != string(payload) {
		t.Fatalf("tab2 after tab1 close: got %q err=%v", got, err)
	}
}

func TestHubSubscribeUserAddsAllTabs(t *testing.T) {
	t.Parallel()

	hub := chathub.NewHub(discardLogger())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})

	tab1 := dialHubConn(t, hub, "user-1", nil, nil, chathub.ConnOptions{})
	tab2 := dialHubConn(t, hub, "user-1", nil, nil, chathub.ConnOptions{})

	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 2
	})

	hub.SubscribeUser("user-1", "chat-new")
	if got := hub.ChatConnCount("chat-new"); got != 2 {
		t.Fatalf("ChatConnCount(chat-new) = %d, want 2", got)
	}

	msg := []byte(`{"ok":true}`)
	hub.Broadcast("chat-new", msg)

	for _, c := range []*websocket.Conn{tab1, tab2} {
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		_, got, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if string(got) != string(msg) {
			t.Errorf("got %s, want %s", got, msg)
		}
	}
}

func TestHubSlowOperationDoesNotBlockBroadcast(t *testing.T) {
	t.Parallel()

	hub := chathub.NewHub(discardLogger())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})

	opStarted := make(chan struct{})
	releaseOp := make(chan struct{})

	slowHandler := opHandlerFunc(func(ctx context.Context, _ chathub.Session, _ []byte) (chathub.Response, bool) {
		close(opStarted)
		select {
		case <-releaseOp:
		case <-ctx.Done():
		}
		return chathub.SuccessResponse(1, chathub.OpSendMessage, nil), false
	})

	sender := dialHubConn(t, hub, "user-1", []string{"chat-a"}, slowHandler, chathub.ConnOptions{})
	receiver := dialHubConn(t, hub, "user-2", []string{"chat-a"}, nil, chathub.ConnOptions{})

	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 2
	})

	if err := sender.WriteMessage(websocket.TextMessage, []byte(`{"id":1,"operation":"send_message"}`)); err != nil {
		t.Fatalf("write: %v", err)
	}

	select {
	case <-opStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for slow op to start")
	}

	broadcast := []byte(`{"operation_type":"broadcast","success":true}`)
	hub.Broadcast("chat-a", broadcast)

	_ = receiver.SetReadDeadline(time.Now().Add(time.Second))
	_, got, err := receiver.ReadMessage()
	if err != nil {
		close(releaseOp)
		t.Fatalf("receiver read while sender op blocked: %v", err)
	}
	if string(got) != string(broadcast) {
		t.Errorf("got %s, want %s", got, broadcast)
	}

	close(releaseOp)
}

func TestHubCloseAfterOperationDeliversResponseThenCloses(t *testing.T) {
	t.Parallel()

	hub := chathub.NewHub(discardLogger())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})

	handler := opHandlerFunc(func(context.Context, chathub.Session, []byte) (chathub.Response, bool) {
		return chathub.ErrorResponse(7, chathub.OpSendMessage, "unauthorized"), true
	})

	client := dialHubConn(t, hub, "user-1", []string{"chat-a"}, handler, chathub.ConnOptions{})
	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 1
	})

	if err := client.WriteMessage(websocket.TextMessage, []byte(`{"id":7,"operation":"send_message"}`)); err != nil {
		t.Fatalf("write: %v", err)
	}

	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	_, raw, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}

	var resp chathub.Response
	if err = json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.ID != 7 || resp.Success || resp.Error != "unauthorized" {
		t.Errorf("resp = %+v, want id=7 success=false error=unauthorized", resp)
	}

	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err = client.ReadMessage(); err == nil {
		t.Fatal("expected websocket to close after closeAfter response")
	}

	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 0
	})
}

func TestHubShutdownClosesActiveConnectionsAndRejectsNew(t *testing.T) {
	t.Parallel()

	hub := chathub.NewHub(discardLogger())

	client := dialHubConn(t, hub, "user-1", []string{"chat-a"}, nil, chathub.ConnOptions{})
	waitForCondition(t, time.Second, func() bool {
		return hub.ConnCount() == 1
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if err := hub.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}

	if hub.ConnCount() != 0 {
		t.Errorf("ConnCount() after shutdown = %d, want 0", hub.ConnCount())
	}

	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := client.ReadMessage(); err == nil {
		t.Fatal("expected client connection to close on shutdown")
	}

	extra := chathub.NewConn(discardLogger(), nil, "user-2", "tok", nil, nil, chathub.ConnOptions{})
	if hub.ServeConn(extra) {
		t.Fatal("ServeConn() = true after shutdown, want false")
	}
}
