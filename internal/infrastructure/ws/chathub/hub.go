package chathub

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"
)

type Hub struct {
	log *slog.Logger

	mu     sync.RWMutex
	closed bool
	stopCh chan struct{}
	conns  map[uuid.UUID]*Conn
	byChat map[string]map[uuid.UUID]*Conn
	byUser map[string]map[uuid.UUID]*Conn

	wg sync.WaitGroup
}

func NewHub(log *slog.Logger) *Hub {
	return &Hub{
		log:    log,
		stopCh: make(chan struct{}),
		conns:  make(map[uuid.UUID]*Conn),
		byChat: make(map[string]map[uuid.UUID]*Conn),
		byUser: make(map[string]map[uuid.UUID]*Conn),
	}
}

func (h *Hub) Start(ctx context.Context) error {
	select {
	case <-ctx.Done():
	case <-h.stopCh:
	}

	return nil
}

func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	if !h.closed {
		h.closed = true
		close(h.stopCh)
	}
	active := make([]*Conn, 0, len(h.conns))
	for _, conn := range h.conns {
		active = append(active, conn)
	}
	h.mu.Unlock()

	for _, conn := range active {
		conn.Close()
	}

	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		for _, conn := range active {
			conn.ForceClose()
		}
		return ctx.Err()
	}
}

func (h *Hub) ServeConn(conn *Conn) bool {
	if !h.register(conn) {
		conn.ForceClose()
		return false
	}

	go func() {
		defer h.unregister(conn)
		conn.Run()
	}()

	return true
}

func (h *Hub) register(conn *Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return false
	}

	h.conns[conn.id] = conn

	userConns, ok := h.byUser[conn.userID]
	if !ok {
		userConns = make(map[uuid.UUID]*Conn)
		h.byUser[conn.userID] = userConns
	}
	userConns[conn.id] = conn

	for chatID := range conn.chats {
		chatConns, exists := h.byChat[chatID]
		if !exists {
			chatConns = make(map[uuid.UUID]*Conn)
			h.byChat[chatID] = chatConns
		}
		chatConns[conn.id] = conn
	}

	h.wg.Add(1)

	h.log.Info("WebSocket client registered",
		"conn_id", conn.id.String(),
		"user_id", conn.userID,
		"chats", len(conn.chats),
	)

	return true
}

func (h *Hub) unregister(conn *Conn) {
	h.mu.Lock()
	if _, exists := h.conns[conn.id]; !exists {
		h.mu.Unlock()
		return
	}

	delete(h.conns, conn.id)

	if userConns, ok := h.byUser[conn.userID]; ok {
		delete(userConns, conn.id)
		if len(userConns) == 0 {
			delete(h.byUser, conn.userID)
		}
	}

	for chatID := range conn.chats {
		if chatConns, ok := h.byChat[chatID]; ok {
			delete(chatConns, conn.id)
			if len(chatConns) == 0 {
				delete(h.byChat, chatID)
			}
		}
	}

	h.mu.Unlock()
	h.wg.Done()

	h.log.Info("WebSocket client unregistered",
		"conn_id", conn.id.String(),
		"user_id", conn.userID,
	)
}

func (h *Hub) SubscribeUser(userID, chatID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	userConns, ok := h.byUser[userID]
	if !ok || len(userConns) == 0 {
		return
	}

	chatConns, exists := h.byChat[chatID]
	if !exists {
		chatConns = make(map[uuid.UUID]*Conn, len(userConns))
		h.byChat[chatID] = chatConns
	}

	for connID, conn := range userConns {
		conn.chats[chatID] = struct{}{}
		chatConns[connID] = conn
	}
}

func (h *Hub) Broadcast(chatID string, payload []byte) {
	h.mu.RLock()
	chatConns := h.byChat[chatID]
	if len(chatConns) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*Conn, 0, len(chatConns))
	for _, conn := range chatConns {
		targets = append(targets, conn)
	}
	h.mu.RUnlock()

	for _, conn := range targets {
		if !conn.TrySend(payload) && !conn.IsClosed() {
			h.log.Warn("Client send buffer full, disconnecting",
				"conn_id", conn.id.String(),
				"user_id", conn.userID,
				"chat_id", chatID,
			)
			conn.Close()
		}
	}
}

func (h *Hub) ConnCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.conns)
}

func (h *Hub) ChatConnCount(chatID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.byChat[chatID])
}
