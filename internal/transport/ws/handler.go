package ws

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

const (
	defaultCookieName  = "jwt"
	defaultGRPCTimeout = 5 * time.Second
	bearerPrefix       = "bearer "
	readBufferSize     = 1024
	writeBufferSize    = 1024
)

type TokenParser interface {
	Do(token domainUser.JWTToken) (domainUser.IDClaims, domainUser.EmailClaims, error)
	ExpiresAt(token domainUser.JWTToken) (time.Time, error)
}

type UserChatsProvider interface {
	ListUserChatIDs(ctx context.Context, token string, userID uuid.UUID) ([]string, error)
}

type Hub interface {
	ServeConn(conn *chathub.Conn) bool
}

type Options struct {
	CookieName     string
	AllowedOrigins []string
	GRPCTimeout    time.Duration
	ConnOptions    chathub.ConnOptions
}

type UpgradeHandler struct {
	log            *slog.Logger
	parser         TokenParser
	chats          UserChatsProvider
	hub            Hub
	opHandler      chathub.OperationHandler
	upgrader       websocket.Upgrader
	cookieName     string
	allowedOrigins []string
	grpcTimeout    time.Duration
	connOptions    chathub.ConnOptions
}

func NewUpgradeHandler(
	log *slog.Logger,
	parser TokenParser,
	chats UserChatsProvider,
	hub Hub,
	opHandler chathub.OperationHandler,
	opts Options,
) *UpgradeHandler {
	cookieName := opts.CookieName
	if cookieName == "" {
		cookieName = defaultCookieName
	}

	grpcTimeout := opts.GRPCTimeout
	if grpcTimeout <= 0 {
		grpcTimeout = defaultGRPCTimeout
	}

	allowedOrigins := slices.Clone(opts.AllowedOrigins)

	return &UpgradeHandler{
		log:            log,
		parser:         parser,
		chats:          chats,
		hub:            hub,
		opHandler:      opHandler,
		cookieName:     cookieName,
		allowedOrigins: allowedOrigins,
		grpcTimeout:    grpcTimeout,
		connOptions:    opts.ConnOptions,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  readBufferSize,
			WriteBufferSize: writeBufferSize,
			CheckOrigin: func(r *http.Request) bool {
				return isOriginAllowed(r.Header.Get("Origin"), allowedOrigins)
			},
		},
	}
}

func NewMux(upgradeHandler http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /ws", upgradeHandler)
	mux.HandleFunc("GET /healthz", health)

	return mux
}

func (h *UpgradeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !isOriginAllowed(r.Header.Get("Origin"), h.allowedOrigins) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}

	token := extractToken(r, h.cookieName)
	if token == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	idClaim, _, err := h.parser.Do(domainUser.JWTToken(token))
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	userID, err := uuid.Parse(string(idClaim))
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	expiresAt, err := h.parser.ExpiresAt(domainUser.JWTToken(token))
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	chatCtx, cancel := context.WithTimeout(r.Context(), h.grpcTimeout)
	chatIDs, err := h.chats.ListUserChatIDs(chatCtx, token, userID)
	cancel()
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.log.Error("Failed to fetch user chat ids",
			"user_id", userID.String(),
			"error", err.Error(),
		)
		http.Error(w, "failed to initialize session", http.StatusBadGateway)
		return
	}

	socket, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Warn("WebSocket upgrade failed",
			"user_id", userID.String(),
			"error", err.Error(),
		)
		return
	}

	connOptions := h.connOptions
	connOptions.ExpiresAt = expiresAt

	conn := chathub.NewConn(
		h.log,
		socket,
		userID.String(),
		token,
		chatIDs,
		h.opHandler,
		connOptions,
	)

	if !h.hub.ServeConn(conn) {
		h.log.Warn("Hub rejected connection during shutdown", "user_id", userID.String())
	}
}

func isOriginAllowed(origin string, allowed []string) bool {
	if origin == "" {
		return true
	}

	return slices.Contains(allowed, origin)
}

func extractToken(r *http.Request, cookieName string) string {
	if cookie, err := r.Cookie(cookieName); err == nil && cookie.Value != "" {
		return cookie.Value
	}

	auth := r.Header.Get("Authorization")
	if len(auth) >= len(bearerPrefix) && strings.EqualFold(auth[:len(bearerPrefix)], bearerPrefix) {
		return strings.TrimSpace(auth[len(bearerPrefix):])
	}

	return ""
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}
