package chathub

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	defaultWriteWait      = 10 * time.Second
	defaultPongWait       = 60 * time.Second
	defaultPingPeriod     = 50 * time.Second
	defaultMaxMessageSize = 16 * 1024
	defaultSendBuffer     = 256
	defaultOpTimeout      = 5 * time.Second
	closeFrameTimeout     = 2 * time.Second
)

type ConnOptions struct {
	WriteWait      time.Duration
	PongWait       time.Duration
	PingPeriod     time.Duration
	MaxMessageSize int64
	SendBuffer     int
	OpTimeout      time.Duration
	ExpiresAt      time.Time
}

func (o ConnOptions) withDefaults() ConnOptions {
	if o.WriteWait <= 0 {
		o.WriteWait = defaultWriteWait
	}
	if o.PongWait <= 0 {
		o.PongWait = defaultPongWait
	}
	if o.PingPeriod <= 0 {
		o.PingPeriod = defaultPingPeriod
		if o.PingPeriod >= o.PongWait {
			o.PingPeriod = (o.PongWait * 9) / 10
		}
		if o.PingPeriod <= 0 {
			o.PingPeriod = time.Millisecond
		}
	}
	if o.MaxMessageSize <= 0 {
		o.MaxMessageSize = defaultMaxMessageSize
	}
	if o.SendBuffer <= 0 {
		o.SendBuffer = defaultSendBuffer
	}
	if o.OpTimeout <= 0 {
		o.OpTimeout = defaultOpTimeout
	}

	return o
}

type outboundFrame struct {
	payload    []byte
	closeAfter bool
}

type Conn struct {
	log     *slog.Logger
	id      uuid.UUID
	userID  string
	token   string
	chats   map[string]struct{}
	socket  *websocket.Conn
	send    chan outboundFrame
	handler OperationHandler
	opts    ConnOptions

	ctx             context.Context
	cancel          context.CancelFunc
	closeSocketOnce sync.Once
}

func NewConn(
	log *slog.Logger,
	socket *websocket.Conn,
	userID string,
	token string,
	chatIDs []string,
	handler OperationHandler,
	opts ConnOptions,
) *Conn {
	opts = opts.withDefaults()
	ctx, cancel := context.WithCancel(context.Background())

	chats := make(map[string]struct{}, len(chatIDs))
	for _, chatID := range chatIDs {
		chats[chatID] = struct{}{}
	}

	return &Conn{
		log:     log,
		id:      uuid.New(),
		userID:  userID,
		token:   token,
		chats:   chats,
		socket:  socket,
		send:    make(chan outboundFrame, opts.SendBuffer),
		handler: handler,
		opts:    opts,
		ctx:     ctx,
		cancel:  cancel,
	}
}

func (c *Conn) ID() uuid.UUID {
	return c.id
}

func (c *Conn) UserID() string {
	return c.userID
}

func (c *Conn) IsClosed() bool {
	return c.ctx.Err() != nil
}

func (c *Conn) Close() {
	c.cancel()
}

func (c *Conn) ForceClose() {
	c.cancel()
	c.closeSocket()
}

func (c *Conn) closeSocket() {
	c.closeSocketOnce.Do(func() {
		if c.socket != nil {
			_ = c.socket.Close()
		}
	})
}

func (c *Conn) TrySend(payload []byte) bool {
	return c.enqueue(outboundFrame{payload: payload})
}

func (c *Conn) enqueue(frame outboundFrame) bool {
	select {
	case <-c.ctx.Done():
		return false
	default:
	}

	select {
	case c.send <- frame:
		return true
	case <-c.ctx.Done():
		return false
	default:
		return false
	}
}

func (c *Conn) Run() {
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		c.writePump()
	}()

	c.readPump()
	c.Close()
	<-writeDone
	c.closeSocket()
}

func (c *Conn) readPump() {
	defer c.Close()

	c.socket.SetReadLimit(c.opts.MaxMessageSize)
	if err := c.socket.SetReadDeadline(time.Now().Add(c.opts.PongWait)); err != nil {
		c.log.Error("Failed to set initial read deadline",
			"conn_id", c.id.String(),
			"user_id", c.userID,
			"error", err.Error(),
		)
		return
	}

	c.socket.SetPongHandler(func(string) error {
		return c.socket.SetReadDeadline(time.Now().Add(c.opts.PongWait))
	})

	session := Session{
		ConnID: c.id,
		UserID: c.userID,
		Token:  c.token,
	}

	for {
		_, payload, err := c.socket.ReadMessage()
		if err != nil {
			if c.ctx.Err() == nil && websocket.IsUnexpectedCloseError(
				err,
				websocket.CloseNormalClosure,
				websocket.CloseGoingAway,
			) {
				c.log.Warn("WebSocket read closed unexpectedly",
					"conn_id", c.id.String(),
					"user_id", c.userID,
					"error", err.Error(),
				)
			}
			return
		}

		if c.handler == nil {
			continue
		}

		opCtx, opCancel := context.WithTimeout(c.ctx, c.opts.OpTimeout)
		resp, closeAfter := c.handler.Handle(opCtx, session, payload)
		opCancel()

		if c.ctx.Err() != nil {
			return
		}

		encoded, err := json.Marshal(resp)
		if err != nil {
			c.log.Error("Failed to marshal operation response",
				"conn_id", c.id.String(),
				"user_id", c.userID,
				"error", err.Error(),
			)
			continue
		}

		if !c.enqueue(outboundFrame{payload: encoded, closeAfter: closeAfter}) {
			c.log.Warn("Client send buffer full while writing response",
				"conn_id", c.id.String(),
				"user_id", c.userID,
			)
			return
		}

		if closeAfter {
			<-c.ctx.Done()
			return
		}
	}
}

func (c *Conn) writePump() {
	ticker := time.NewTicker(c.opts.PingPeriod)
	defer func() {
		ticker.Stop()
		c.closeSocket()
	}()

	var expired <-chan time.Time
	if !c.opts.ExpiresAt.IsZero() {
		timer := time.NewTimer(time.Until(c.opts.ExpiresAt))
		defer timer.Stop()
		expired = timer.C
	}

	for {
		select {
		case <-c.ctx.Done():
			c.writeCloseFrame(websocket.CloseGoingAway)
			return
		case <-expired:
			c.writeSessionExpired()
			c.Close()
			return
		case frame := <-c.send:
			if err := c.socket.SetWriteDeadline(time.Now().Add(c.opts.WriteWait)); err != nil {
				return
			}
			if err := c.socket.WriteMessage(websocket.TextMessage, frame.payload); err != nil {
				return
			}
			if frame.closeAfter {
				c.writeCloseFrame(websocket.ClosePolicyViolation)
				c.Close()
				return
			}
		case <-ticker.C:
			if err := c.socket.WriteControl(
				websocket.PingMessage,
				nil,
				time.Now().Add(c.opts.WriteWait),
			); err != nil {
				return
			}
		}
	}
}

func (c *Conn) writeSessionExpired() {
	c.log.Info("WebSocket session token expired",
		"conn_id", c.id.String(),
		"user_id", c.userID,
	)

	if err := c.socket.SetWriteDeadline(time.Now().Add(c.opts.WriteWait)); err != nil {
		return
	}
	if err := c.socket.WriteJSON(ErrorResponse(0, OpSession, UnauthorizedMessage)); err != nil {
		return
	}

	c.writeCloseFrame(websocket.ClosePolicyViolation)
}

func (c *Conn) writeCloseFrame(code int) {
	timeout := min(c.opts.WriteWait, closeFrameTimeout)
	_ = c.socket.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(code, ""),
		time.Now().Add(timeout),
	)
}
