//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	chatApp "github.com/D1sordxr/arcane-chat-backend/internal/application/chat"
	messageApp "github.com/D1sordxr/arcane-chat-backend/internal/application/message"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox"
	userApp "github.com/D1sordxr/arcane-chat-backend/internal/application/user"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/apiclient"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/cookie"
	httpCfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/gateway"
	chatHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/chat"
	messageHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/message"
	userHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/interceptor"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/ws"
)

const (
	e2eOrigin    = "http://localhost:3000"
	e2eJWTSecret = "integration-test-jwt-secret"
	e2eStream    = "chat:events:e2e"
)

type stubVoiceUploader struct{}

func (stubVoiceUploader) PresignedPut(
	_ context.Context,
	objectKey, _ string,
	_ int64,
) (string, time.Time, error) {
	return "https://minio.local/voices/" + objectKey, time.Now().Add(15 * time.Minute), nil
}

type wsReplica struct {
	hub *chathub.Hub
	srv *httptest.Server
}

type e2eStack struct {
	gw       *httptest.Server
	replica1 *wsReplica
	replica2 *wsReplica
}

func startWSReplica(
	t *testing.T,
	log *slog.Logger,
	apiClient *apiclient.Client,
	tokenParser *jwt.TokenParser,
) *wsReplica {
	t.Helper()

	hub := chathub.NewHub(log)
	fanout := ws.NewFanoutHandler(log, hub)
	consumer := stream.NewConsumer(log, infra.redisClient, e2eStream, fanout, stream.ConsumerOptions{
		Block:      30 * time.Millisecond,
		Count:      64,
		RetryDelay: 20 * time.Millisecond,
	})

	consumerDone := make(chan error, 1)
	go func() {
		consumerDone <- consumer.Start(t.Context())
	}()

	opHandler := ws.NewOperationHandler(log, apiClient)
	upgradeHandler := ws.NewUpgradeHandler(
		log,
		tokenParser,
		apiClient,
		hub,
		opHandler,
		ws.Options{
			CookieName:     "jwt",
			AllowedOrigins: []string{e2eOrigin},
			GRPCTimeout:    5 * time.Second,
		},
	)

	srv := httptest.NewServer(ws.NewMux(upgradeHandler))

	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = consumer.Shutdown(shutdownCtx)
		if err := <-consumerDone; err != nil {
			t.Errorf("consumer.Start: %v", err)
		}
		_ = hub.Shutdown(shutdownCtx)
	})

	return &wsReplica{hub: hub, srv: srv}
}

func startE2EStack(t *testing.T) *e2eStack {
	t.Helper()

	log := slog.New(slog.DiscardHandler)
	txMgr, userStore, chatStore, messageStore, outboxStore := newStores()

	tokenCreator := jwt.NewTokenCreator(e2eJWTSecret, time.Hour)
	tokenParser := jwt.NewTokenParser(log, e2eJWTSecret)

	userUC := userApp.NewUseCaseWithTracing(userApp.NewUseCase(
		userStore, userStore, userStore, userStore, tokenCreator,
	))
	chatUC := chatApp.NewUseCaseWithTracing(chatApp.NewUseCase(
		chatStore, chatStore, userStore, chatStore, outboxStore, txMgr,
	))
	messageUC := messageApp.NewUseCaseWithTracing(messageApp.NewUseCase(
		messageStore, messageStore, outboxStore, messageStore, stubVoiceUploader{}, chatStore, txMgr,
	))

	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(
		interceptor.NewLogger(log).Unary(),
		interceptor.NewRecovery(log).Unary(),
		interceptor.NewError(log).Unary(),
		interceptor.NewAuth(tokenParser, interceptor.PublicMethods...).Unary(),
	))
	v1.RegisterUserServiceServer(grpcServer, userHandler.NewHandler(userUC))
	v1.RegisterChatServiceServer(grpcServer, chatHandler.NewHandler(chatUC))
	v1.RegisterMessageServiceServer(grpcServer, messageHandler.NewHandler(messageUC))

	var lc net.ListenConfig
	lis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen grpc: %v", err)
	}
	go func() { _ = grpcServer.Serve(lis) }()

	conn, err := grpc.NewClient(
		lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		grpcServer.Stop()
		t.Fatalf("dial grpc: %v", err)
	}

	gw, err := gateway.NewServer(
		t.Context(),
		log,
		&httpCfg.Config{Port: "0", Timeout: 5 * time.Second, IdleTimeout: 5 * time.Second},
		gateway.Options{
			AllowedOrigins: []string{e2eOrigin},
			Cookie:         cookie.Config{Name: "jwt", Path: "/", TTL: time.Hour},
		},
		conn,
		v1.RegisterUserServiceHandler,
		v1.RegisterChatServiceHandler,
		v1.RegisterMessageServiceHandler,
	)
	if err != nil {
		_ = conn.Close()
		grpcServer.Stop()
		t.Fatalf("build gateway: %v", err)
	}

	gwSrv := httptest.NewServer(gw.Handler())

	publisher := stream.NewOutboxPublisher(infra.redisClient, e2eStream, 10000)
	processor := outbox.NewProcessor(
		outboxStore,
		txMgr,
		publisher,
		[]domainOutbox.EntityName{domainOutbox.EntityMessage, domainOutbox.EntityChatMemberAdded},
		50,
	)
	relay := outbox.NewRelay(log, processor, 50, 15*time.Millisecond, 5*time.Second)
	relayDone := make(chan error, 1)
	go func() {
		relayDone <- relay.Start(t.Context())
	}()

	apiClient := apiclient.New(conn)
	r1 := startWSReplica(t, log, apiClient, tokenParser)
	r2 := startWSReplica(t, log, apiClient, tokenParser)

	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = relay.Shutdown(shutdownCtx)
		if err := <-relayDone; err != nil {
			t.Errorf("relay.Start: %v", err)
		}
		gwSrv.CloseClientConnections()
		gwSrv.Close()
		_ = conn.Close()
		grpcServer.Stop()
	})

	time.Sleep(80 * time.Millisecond)

	return &e2eStack{gw: gwSrv, replica1: r1, replica2: r2}
}

type apiResponse struct {
	status  int
	cookies []*http.Cookie
	body    []byte
}

func doAPIJSON(
	t *testing.T,
	srv *httptest.Server,
	method string,
	path string,
	authCookie *http.Cookie,
	body any,
) apiResponse {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s %s body: %v", method, path, err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, reader)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authCookie != nil {
		req.AddCookie(authCookie)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	var buf bytes.Buffer
	if _, err = buf.ReadFrom(resp.Body); err != nil {
		t.Fatalf("read %s %s body: %v", method, path, err)
	}

	return apiResponse{
		status:  resp.StatusCode,
		cookies: resp.Cookies(),
		body:    buf.Bytes(),
	}
}

func registerAndLogin(t *testing.T, srv *httptest.Server, username, email, password string) (string, *http.Cookie) {
	t.Helper()

	reg := doAPIJSON(t, srv, http.MethodPost, "/v1/auth/register", nil, map[string]string{
		"username": username,
		"email":    email,
		"password": password,
	})
	if reg.status != http.StatusOK {
		t.Fatalf("register %s: status=%d body=%s", username, reg.status, reg.body)
	}

	var regOut struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(reg.body, &regOut); err != nil {
		t.Fatalf("unmarshal register: %v", err)
	}

	login := doAPIJSON(t, srv, http.MethodPost, "/v1/auth/login", nil, map[string]string{
		"email":    email,
		"password": password,
	})
	if login.status != http.StatusOK {
		t.Fatalf("login %s: status=%d body=%s", username, login.status, login.body)
	}

	for _, c := range login.cookies {
		if c.Name == "jwt" && c.HttpOnly && c.Value != "" {
			return regOut.UserID, c
		}
	}

	t.Fatalf("login %s did not return HttpOnly jwt cookie", username)
	return "", nil
}

func dialReplicaWS(t *testing.T, replica *wsReplica, authCookie *http.Cookie) *websocket.Conn {
	t.Helper()

	headers := http.Header{}
	headers.Set("Origin", e2eOrigin)
	headers.Set("Cookie", authCookie.Name+"="+authCookie.Value)

	wsURL := "ws" + strings.TrimPrefix(replica.srv.URL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial ws %s: %v", wsURL, err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	waitEventually(t, func() bool {
		return replica.hub.ConnCount() > 0
	})

	return conn
}

func waitEventually(t *testing.T, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

type wsFrame struct {
	ID            int             `json:"id"`
	OperationType string          `json:"operation_type"`
	Success       bool            `json:"success"`
	Data          chathub.Message `json:"data"`
	Error         string          `json:"error"`
}

func sendWSText(t *testing.T, conn *websocket.Conn, reqID int, chatID, content, idemKey string) {
	t.Helper()

	body, err := json.Marshal(chathub.SendMessageBody{
		ChatID:         chatID,
		Content:        content,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("marshal ws body: %v", err)
	}
	frame, err := json.Marshal(chathub.Request{
		ID:        reqID,
		Operation: chathub.OpSendMessage,
		Body:      body,
	})
	if err != nil {
		t.Fatalf("marshal ws frame: %v", err)
	}
	if err = conn.WriteMessage(websocket.TextMessage, frame); err != nil {
		t.Fatalf("write ws frame: %v", err)
	}
}

func readWSFrame(t *testing.T, conn *websocket.Conn) wsFrame {
	t.Helper()

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws frame: %v", err)
	}

	var f wsFrame
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("unmarshal ws frame %q: %v", raw, err)
	}

	return f
}

func readFramesUntilBoth(t *testing.T, conn *websocket.Conn) (wsFrame, wsFrame) {
	t.Helper()

	var (
		ack       wsFrame
		broadcast wsFrame
		gotAck    bool
		gotBcast  bool
	)

	for !gotAck || !gotBcast {
		f := readWSFrame(t, conn)
		switch f.OperationType {
		case chathub.OpSendMessage:
			ack = f
			gotAck = true
		case chathub.OpBroadcast:
			broadcast = f
			gotBcast = true
		}
	}

	return ack, broadcast
}

func createChatViaAPI(t *testing.T, srv *httptest.Server, authCookie *http.Cookie, name string, memberIDs ...string) string {
	t.Helper()

	res := doAPIJSON(t, srv, http.MethodPost, "/v1/chats", authCookie, map[string]any{
		"name":       name,
		"member_ids": memberIDs,
	})
	if res.status != http.StatusOK {
		t.Fatalf("create chat: status=%d body=%s", res.status, res.body)
	}

	var out struct {
		Chat struct {
			ChatID       string `json:"chat_id"`
			Participants []struct {
				UserID string `json:"user_id"`
			} `json:"participants"`
		} `json:"chat"`
	}
	if err := json.Unmarshal(res.body, &out); err != nil {
		t.Fatalf("unmarshal create chat: %v", err)
	}
	if out.Chat.ChatID == "" || len(out.Chat.Participants) != len(memberIDs)+1 {
		t.Fatalf("unexpected create chat response: %s", res.body)
	}

	return out.Chat.ChatID
}

func sendVoiceViaAPI(t *testing.T, srv *httptest.Server, authCookie *http.Cookie, chatID string, duration int) {
	t.Helper()

	upload := doAPIJSON(t, srv, http.MethodPost, "/v1/chats/"+chatID+"/voice-uploads", authCookie, map[string]any{
		"content_type": "audio/webm",
		"size_bytes":   2048,
	})
	if upload.status != http.StatusOK {
		t.Fatalf("create voice upload: status=%d body=%s", upload.status, upload.body)
	}

	var uploadOut struct {
		ObjectKey string `json:"object_key"`
		UploadURL string `json:"upload_url"`
	}
	if err := json.Unmarshal(upload.body, &uploadOut); err != nil || uploadOut.ObjectKey == "" || uploadOut.UploadURL == "" {
		t.Fatalf("unmarshal voice upload: err=%v body=%s", err, upload.body)
	}

	voice := doAPIJSON(t, srv, http.MethodPost, "/v1/chats/"+chatID+"/voice-messages", authCookie, map[string]any{
		"object_key":       uploadOut.ObjectKey,
		"duration_seconds": duration,
		"idempotency_key":  uuid.NewString(),
	})
	if voice.status != http.StatusOK {
		t.Fatalf("send voice message: status=%d body=%s", voice.status, voice.body)
	}
}

func assertHistoryAndPreviews(t *testing.T, srv *httptest.Server, authCookie *http.Cookie, chatID, wantText string, wantVoiceDur int32) {
	t.Helper()

	list := doAPIJSON(t, srv, http.MethodGet, "/v1/chats/"+chatID+"/messages?page.limit=10", authCookie, nil)
	if list.status != http.StatusOK {
		t.Fatalf("list messages: status=%d body=%s", list.status, list.body)
	}

	var listOut struct {
		Messages []struct {
			Type    string `json:"type"`
			Content string `json:"content"`
			Voice   *struct {
				DurationSeconds int32 `json:"duration_seconds"`
			} `json:"voice"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(list.body, &listOut); err != nil {
		t.Fatalf("unmarshal list messages: %v", err)
	}
	if len(listOut.Messages) != 2 {
		t.Fatalf("messages count = %d, want 2; body=%s", len(listOut.Messages), list.body)
	}
	if listOut.Messages[0].Type != "MESSAGE_TYPE_VOICE" || listOut.Messages[0].Voice == nil || listOut.Messages[0].Voice.DurationSeconds != wantVoiceDur {
		t.Errorf("latest message = %+v, want voice dur=%d", listOut.Messages[0], wantVoiceDur)
	}
	if listOut.Messages[1].Type != "MESSAGE_TYPE_TEXT" || listOut.Messages[1].Content != wantText {
		t.Errorf("second message = %+v, want text %q", listOut.Messages[1], wantText)
	}

	previews := doAPIJSON(t, srv, http.MethodGet, "/v1/chats", authCookie, nil)
	if previews.status != http.StatusOK {
		t.Fatalf("list chats: status=%d body=%s", previews.status, previews.body)
	}

	var previewsOut struct {
		Chats []struct {
			ChatID      string `json:"chat_id"`
			LastMessage *struct {
				Type string `json:"type"`
			} `json:"last_message"`
			Participants []struct {
				UserID string `json:"user_id"`
			} `json:"participants"`
		} `json:"chats"`
	}
	if err := json.Unmarshal(previews.body, &previewsOut); err != nil {
		t.Fatalf("unmarshal previews: %v", err)
	}
	if len(previewsOut.Chats) != 1 ||
		previewsOut.Chats[0].ChatID != chatID ||
		previewsOut.Chats[0].LastMessage == nil ||
		previewsOut.Chats[0].LastMessage.Type != "MESSAGE_TYPE_VOICE" ||
		len(previewsOut.Chats[0].Participants) != 2 {
		t.Fatalf("unexpected previews: %s", previews.body)
	}
}

func assertDuplicateRegisterConflict(t *testing.T, srv *httptest.Server, email string) {
	t.Helper()

	dup := doAPIJSON(t, srv, http.MethodPost, "/v1/auth/register", nil, map[string]string{
		"username": "alice_dup",
		"email":    email,
		"password": "password123",
	})
	if dup.status != http.StatusConflict || !strings.Contains(string(dup.body), "USER_ALREADY_EXISTS") {
		t.Fatalf("duplicate register = (%d, %s), want 409 USER_ALREADY_EXISTS", dup.status, dup.body)
	}
}

func TestEndToEndChatFlowAcrossTwoWSReplicas(t *testing.T) {
	resetState(t)

	stack := startE2EStack(t)

	aliceID, aliceCookie := registerAndLogin(t, stack.gw, "alice", "alice@example.com", "password123")
	bobID, bobCookie := registerAndLogin(t, stack.gw, "bob", "bob@example.com", "password123")
	assertDuplicateRegisterConflict(t, stack.gw, "ALICE@example.com")

	aliceWS := dialReplicaWS(t, stack.replica1, aliceCookie)
	bobWS := dialReplicaWS(t, stack.replica2, bobCookie)

	chatID := createChatViaAPI(t, stack.gw, aliceCookie, "cross-replica", bobID)

	waitEventually(t, func() bool {
		return stack.replica1.hub.ChatConnCount(chatID) == 1 &&
			stack.replica2.hub.ChatConnCount(chatID) == 1
	})

	idemKey := uuid.NewString()
	sendWSText(t, aliceWS, 1, chatID, "hello across replicas", idemKey)

	aliceAck, aliceBroadcast := readFramesUntilBoth(t, aliceWS)
	if !aliceAck.Success || aliceAck.ID != 1 || aliceAck.Data.ID == 0 || aliceAck.Data.UserID != aliceID {
		t.Fatalf("unexpected alice ack: %+v", aliceAck)
	}
	if !aliceBroadcast.Success || aliceBroadcast.Data.ID != aliceAck.Data.ID {
		t.Fatalf("unexpected alice broadcast: %+v", aliceBroadcast)
	}

	bobBroadcast := readWSFrame(t, bobWS)
	if bobBroadcast.OperationType != chathub.OpBroadcast ||
		!bobBroadcast.Success ||
		bobBroadcast.Data.ID != aliceAck.Data.ID ||
		bobBroadcast.Data.Content != "hello across replicas" {
		t.Fatalf("unexpected bob broadcast on replica 2: %+v", bobBroadcast)
	}

	sendWSText(t, aliceWS, 2, chatID, "hello retry", idemKey)
	retryAck := readWSFrame(t, aliceWS)
	if retryAck.OperationType != chathub.OpSendMessage || !retryAck.Success || retryAck.Data.ID != aliceAck.Data.ID {
		t.Fatalf("retry ack = %+v, want deduplicated id=%d", retryAck, aliceAck.Data.ID)
	}

	sendVoiceViaAPI(t, stack.gw, bobCookie, chatID, 12)

	aliceVoiceBroadcast := readWSFrame(t, aliceWS)
	if aliceVoiceBroadcast.OperationType != chathub.OpBroadcast ||
		aliceVoiceBroadcast.Data.Type != "voice" ||
		aliceVoiceBroadcast.Data.Voice == nil ||
		aliceVoiceBroadcast.Data.Voice.DurationSeconds != 12 {
		t.Fatalf("unexpected voice broadcast on replica 1: %+v", aliceVoiceBroadcast)
	}

	assertHistoryAndPreviews(t, stack.gw, bobCookie, chatID, "hello across replicas", 12)
}
