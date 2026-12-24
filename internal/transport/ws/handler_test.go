package ws_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/ws"
)

type stubTokenParser struct {
	fn  func(token domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error)
	ttl time.Duration
}

func (s *stubTokenParser) Do(token domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error) {
	return s.fn(token)
}

func (s *stubTokenParser) ExpiresAt(domainUser.JWTToken) (time.Time, error) {
	if s.ttl > 0 {
		return time.Now().Add(s.ttl), nil
	}

	return time.Now().Add(time.Hour), nil
}

type stubChatsProvider struct {
	fn func(ctx context.Context, token string, userID uuid.UUID) ([]string, error)
}

func (s *stubChatsProvider) ListUserChatIDs(ctx context.Context, token string, userID uuid.UUID) ([]string, error) {
	return s.fn(ctx, token, userID)
}

type stubMessageSender struct {
	fn func(ctx context.Context, token, chatID, content, idempotencyKey string) (chathub.Message, error)
}

func (s *stubMessageSender) SendMessage(
	ctx context.Context,
	token string,
	chatID string,
	content string,
	idempotencyKey string,
) (chathub.Message, error) {
	return s.fn(ctx, token, chatID, content, idempotencyKey)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return data
}

func TestHealthzReturnsOK(t *testing.T) {
	t.Parallel()

	handler := ws.NewUpgradeHandler(discardLogger(), nil, nil, nil, nil, ws.Options{})
	mux := ws.NewMux(handler)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestUpgradeRejectsBadOriginAndUnauthorized(t *testing.T) {
	t.Parallel()

	userID := uuid.New()

	parser := &stubTokenParser{
		fn: func(token domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error) {
			if token == "valid-token" {
				return domainUser.IDClaims(userID.String()), "user@example.com", nil
			}
			return "", "", errors.New("bad token")
		},
	}

	chats := &stubChatsProvider{
		fn: func(context.Context, string, uuid.UUID) ([]string, error) {
			t.Fatal("ListUserChatIDs should not be called")
			return nil, nil
		},
	}

	handler := ws.NewUpgradeHandler(
		discardLogger(),
		parser,
		chats,
		chathub.NewHub(discardLogger()),
		nil,
		ws.Options{
			CookieName:     "jwt",
			AllowedOrigins: []string{"http://localhost:3000"},
		},
	)
	mux := ws.NewMux(handler)

	t.Run("disallowed_origin", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", nil)
		req.Header.Set("Origin", "https://evil.example")
		req.AddCookie(&http.Cookie{Name: "jwt", Value: "valid-token"})

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("missing_cookie", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", nil)
		req.Header.Set("Origin", "http://localhost:3000")

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("invalid_jwt", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		req.AddCookie(&http.Cookie{Name: "jwt", Value: "expired-token"})

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})
}

func TestUpgradeMapsGRPCListChatsErrors(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	parser := &stubTokenParser{
		fn: func(domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error) {
			return domainUser.IDClaims(userID.String()), "user@example.com", nil
		},
	}

	cases := []struct {
		name       string
		grpcErr    error
		wantStatus int
	}{
		{
			name:       "unauthenticated",
			grpcErr:    status.Error(codes.Unauthenticated, "expired"),
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "unavailable",
			grpcErr:    status.Error(codes.Unavailable, "down"),
			wantStatus: http.StatusBadGateway,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			chats := &stubChatsProvider{
				fn: func(context.Context, string, uuid.UUID) ([]string, error) {
					return nil, tc.grpcErr
				},
			}
			handler := ws.NewUpgradeHandler(
				discardLogger(),
				parser,
				chats,
				chathub.NewHub(discardLogger()),
				nil,
				ws.Options{AllowedOrigins: []string{"http://localhost:3000"}},
			)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", nil)
			req.Header.Set("Origin", "http://localhost:3000")
			req.AddCookie(&http.Cookie{Name: "jwt", Value: "tok"})

			rec := httptest.NewRecorder()
			ws.NewMux(handler).ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

type wsTestEnv struct {
	hub    *chathub.Hub
	conn   *websocket.Conn
	userID uuid.UUID
	chatID string
	now    time.Time
}

func startWSTestEnv(t *testing.T, sender ws.MessageSender) *wsTestEnv {
	t.Helper()

	return startWSTestEnvWithTTL(t, sender, time.Hour)
}

func startWSTestEnvWithTTL(t *testing.T, sender ws.MessageSender, ttl time.Duration) *wsTestEnv {
	t.Helper()

	userID := uuid.New()
	chatID := uuid.NewString()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	hub := chathub.NewHub(discardLogger())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})

	parser := &stubTokenParser{
		ttl: ttl,
		fn: func(token domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error) {
			if token != "good-jwt" {
				return "", "", errors.New("invalid")
			}
			return domainUser.IDClaims(userID.String()), "user@example.com", nil
		},
	}

	chats := &stubChatsProvider{
		fn: func(_ context.Context, token string, id uuid.UUID) ([]string, error) {
			if token != "good-jwt" || id != userID {
				return nil, status.Error(codes.Unauthenticated, "mismatch")
			}
			return []string{chatID}, nil
		},
	}

	opHandler := ws.NewOperationHandler(discardLogger(), sender)
	upgradeHandler := ws.NewUpgradeHandler(
		discardLogger(),
		parser,
		chats,
		hub,
		opHandler,
		ws.Options{
			CookieName:     "jwt",
			AllowedOrigins: []string{"http://localhost:3000"},
		},
	)

	srv := httptest.NewServer(ws.NewMux(upgradeHandler))
	t.Cleanup(srv.Close)

	headers := http.Header{}
	headers.Set("Origin", "http://localhost:3000")
	headers.Set("Cookie", "jwt=good-jwt")

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial /ws: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	deadline := time.Now().Add(time.Second)
	for hub.ConnCount() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for websocket registration in hub")
		}
		time.Sleep(time.Millisecond)
	}

	return &wsTestEnv{
		hub:    hub,
		conn:   conn,
		userID: userID,
		chatID: chatID,
		now:    now,
	}
}

func writeSendMessage(t *testing.T, conn *websocket.Conn, id int, body chathub.SendMessageBody) {
	t.Helper()

	rawBody, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	reqFrame, err := json.Marshal(chathub.Request{
		ID:        id,
		Operation: chathub.OpSendMessage,
		Body:      rawBody,
	})
	if err != nil {
		t.Fatalf("marshal req: %v", err)
	}
	if err = conn.WriteMessage(websocket.TextMessage, reqFrame); err != nil {
		t.Fatalf("write send_message: %v", err)
	}
}

func readJSONFrame(t *testing.T, conn *websocket.Conn, dst any) {
	t.Helper()

	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	if err = json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal frame: %v", err)
	}
}

func TestWebSocketEndToEndSendAndFanout(t *testing.T) {
	t.Parallel()

	var env *wsTestEnv
	sender := &stubMessageSender{
		fn: func(_ context.Context, token, gotChatID, content, key string) (chathub.Message, error) {
			if token != "good-jwt" || gotChatID != env.chatID || key != "idem-1" {
				t.Errorf("SendMessage args = (%q, %q, %q)", token, gotChatID, key)
			}
			return chathub.Message{
				ID:        101,
				UserID:    env.userID.String(),
				ChatID:    gotChatID,
				Content:   content,
				Timestamp: env.now,
			}, nil
		},
	}

	env = startWSTestEnv(t, sender)

	writeSendMessage(t, env.conn, 1, chathub.SendMessageBody{
		ChatID:         env.chatID,
		Content:        "hello world",
		IdempotencyKey: "idem-1",
	})

	var ack struct {
		ID            int             `json:"id"`
		OperationType string          `json:"operation_type"`
		Success       bool            `json:"success"`
		Data          chathub.Message `json:"data"`
	}
	readJSONFrame(t, env.conn, &ack)
	if ack.ID != 1 || ack.OperationType != chathub.OpSendMessage || !ack.Success || ack.Data.ID != 101 {
		t.Fatalf("unexpected ack: %+v", ack)
	}

	fanout := ws.NewFanoutHandler(discardLogger(), env.hub)
	eventPayload := mustMarshal(t, chathub.Message{
		ID:        101,
		UserID:    env.userID.String(),
		ChatID:    env.chatID,
		Content:   "hello world",
		Timestamp: env.now,
	})
	if err := fanout.HandleEvent(context.Background(), stream.Event{
		StreamID: "1-0",
		OutboxID: uuid.NewString(),
		Entity:   string(domainOutbox.EntityMessage),
		Payload:  eventPayload,
	}); err != nil {
		t.Fatalf("HandleEvent: %v", err)
	}

	var bcast struct {
		OperationType string          `json:"operation_type"`
		Success       bool            `json:"success"`
		Data          chathub.Message `json:"data"`
	}
	readJSONFrame(t, env.conn, &bcast)
	if bcast.OperationType != chathub.OpBroadcast || !bcast.Success || bcast.Data.ID != 101 {
		t.Fatalf("unexpected broadcast: %+v", bcast)
	}
}

func TestWebSocketOperationErrorsAndUnauthenticatedClose(t *testing.T) {
	t.Parallel()

	sender := &stubMessageSender{
		fn: func(_ context.Context, _, _, content, _ string) (chathub.Message, error) {
			if content == "forbidden" {
				return chathub.Message{}, status.Error(codes.PermissionDenied, "not a member")
			}
			return chathub.Message{}, status.Error(codes.Unauthenticated, "token expired")
		},
	}

	env := startWSTestEnv(t, sender)

	writeSendMessage(t, env.conn, 2, chathub.SendMessageBody{ChatID: env.chatID, Content: "forbidden"})
	var deniedResp chathub.Response
	readJSONFrame(t, env.conn, &deniedResp)
	if deniedResp.ID != 2 || deniedResp.Success || deniedResp.Error != "not a member" {
		t.Fatalf("denied resp = %+v", deniedResp)
	}

	writeSendMessage(t, env.conn, 3, chathub.SendMessageBody{ChatID: env.chatID, Content: "expired"})
	var unauthResp chathub.Response
	readJSONFrame(t, env.conn, &unauthResp)
	if unauthResp.ID != 3 || unauthResp.Success || unauthResp.Error != "unauthorized" {
		t.Fatalf("unauth resp = %+v", unauthResp)
	}

	_ = env.conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := env.conn.ReadMessage(); err == nil {
		t.Fatal("expected websocket to close after unauthenticated RPC")
	}
}

func TestFanoutSubscribesOpenClientOnChatMemberAddedAndDeliversVoice(t *testing.T) {
	t.Parallel()

	env := startWSTestEnv(t, &stubMessageSender{})
	newChatID := uuid.NewString()
	fanout := ws.NewFanoutHandler(discardLogger(), env.hub)

	memberPayload := mustMarshal(t, chathub.MemberAddedEvent{
		ChatID: newChatID,
		UserID: env.userID.String(),
	})
	if err := fanout.HandleEvent(context.Background(), stream.Event{
		StreamID: "2-0",
		OutboxID: uuid.NewString(),
		Entity:   string(domainOutbox.EntityChatMemberAdded),
		Payload:  memberPayload,
	}); err != nil {
		t.Fatalf("HandleEvent(chat_member_added): %v", err)
	}

	voicePayload := mustMarshal(t, chathub.Message{
		ID:     505,
		UserID: uuid.NewString(),
		ChatID: newChatID,
		Type:   "voice",
		Voice: &chathub.Voice{
			ObjectKey:       newChatID + "/voice-1",
			DurationSeconds: 18,
		},
		Timestamp: env.now,
	})
	if err := fanout.HandleEvent(context.Background(), stream.Event{
		StreamID: "2-1",
		OutboxID: uuid.NewString(),
		Entity:   string(domainOutbox.EntityMessage),
		Payload:  voicePayload,
	}); err != nil {
		t.Fatalf("HandleEvent(voice message): %v", err)
	}

	var bcast struct {
		OperationType string          `json:"operation_type"`
		Success       bool            `json:"success"`
		Data          chathub.Message `json:"data"`
	}
	readJSONFrame(t, env.conn, &bcast)
	if bcast.OperationType != chathub.OpBroadcast || !bcast.Success {
		t.Fatalf("unexpected frame: %+v", bcast)
	}
	if bcast.Data.ID != 505 || bcast.Data.ChatID != newChatID || bcast.Data.Type != "voice" || bcast.Data.Voice == nil || bcast.Data.Voice.DurationSeconds != 18 {
		t.Fatalf("unexpected voice message data: %+v", bcast.Data)
	}
}

func TestUpgradeClosesConnectionWhenTokenExpires(t *testing.T) {
	t.Parallel()

	env := startWSTestEnvWithTTL(t, nil, 300*time.Millisecond)

	if err := env.conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}

	var resp chathub.Response
	if err := env.conn.ReadJSON(&resp); err != nil {
		t.Fatalf("read session frame: %v", err)
	}
	if resp.Success || resp.OperationType != chathub.OpSession || resp.Error != chathub.UnauthorizedMessage {
		t.Fatalf("resp = %+v, want unauthorized session frame", resp)
	}

	_, _, err := env.conn.ReadMessage()
	if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("read err = %v, want close code %d", err, websocket.ClosePolicyViolation)
	}

	deadline := time.Now().Add(time.Second)
	for env.hub.ConnCount() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("ConnCount() = %d, want 0", env.hub.ConnCount())
		}
		time.Sleep(time.Millisecond)
	}
}
