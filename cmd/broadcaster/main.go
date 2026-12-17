package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

const (
	defaultServerURL = "ws://localhost:8081/ws"
	defaultOrigin    = "http://localhost:3000"
	defaultChatID    = "6585d0ad-f705-4723-8f9d-0b46c69290fa"
	messageRate      = time.Millisecond
)

type client struct {
	conn    *websocket.Conn
	chatID  string
	counter int
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("Broadcaster error: %v", err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	wsURL := envOrDefault("WS_URL", defaultServerURL)
	origin := envOrDefault("WS_ORIGIN", defaultOrigin)
	chatID := envOrDefault("CHAT_ID", defaultChatID)
	token := os.Getenv("JWT_TOKEN")

	c, err := dial(ctx, wsURL, origin, token, chatID)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer c.close()

	c.run(ctx)
	return nil
}

func dial(ctx context.Context, wsURL, origin, token, chatID string) (*client, error) {
	headers := http.Header{}
	headers.Set("Origin", origin)
	if token != "" {
		headers.Set("Cookie", "jwt="+token)
	}

	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, wsURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("dial websocket: %w", err)
	}

	return &client{
		conn:   conn,
		chatID: chatID,
	}, nil
}

func (c *client) close() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *client) run(ctx context.Context) {
	ticker := time.NewTicker(messageRate)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("Shutting down broadcaster")
			return
		case <-ticker.C:
			if err := c.sendMessage(); err != nil {
				log.Printf("Send failed: %v", err)
				return
			}
			c.counter++
		}
	}
}

func (c *client) sendMessage() error {
	body, err := json.Marshal(chathub.SendMessageBody{
		ChatID:         c.chatID,
		Content:        fmt.Sprintf("Hello World! %d", c.counter),
		IdempotencyKey: uuid.NewString(),
	})
	if err != nil {
		return fmt.Errorf("marshal body: %w", err)
	}

	reqBytes, err := json.Marshal(chathub.Request{
		ID:        c.counter,
		Operation: chathub.OpSendMessage,
		Body:      body,
	})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	if err = c.conn.WriteMessage(websocket.TextMessage, reqBytes); err != nil {
		return fmt.Errorf("write message: %w", err)
	}

	_, response, err := c.conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("read message: %w", err)
	}

	log.Printf("Received response: %s", response)
	return nil
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}
