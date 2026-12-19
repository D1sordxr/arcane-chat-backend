package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	listenerInitialBackoff = time.Second
	listenerMaxBackoff     = 5 * time.Second
	listenerCloseTimeout   = 2 * time.Second
)

type OutboxListener struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	channel string
}

func NewOutboxListener(pool *pgxpool.Pool, log *slog.Logger, channel string) *OutboxListener {
	if channel == "" {
		channel = OutboxNotifyChannel
	}

	return &OutboxListener{
		pool:    pool,
		log:     log,
		channel: channel,
	}
}

func (l *OutboxListener) Listen(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{}, 1)

	go func() {
		defer close(ch)

		backoff := listenerInitialBackoff
		for ctx.Err() == nil {
			subscribed, err := l.listenOnce(ctx, ch)
			if ctx.Err() != nil {
				return
			}
			if subscribed {
				backoff = listenerInitialBackoff
			}

			l.log.Warn("Outbox listener disconnected, retrying",
				"channel", l.channel,
				"error", err.Error(),
				"backoff", backoff,
			)

			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}

			backoff = min(backoff*2, listenerMaxBackoff)
		}
	}()

	return ch
}

func (l *OutboxListener) listenOnce(ctx context.Context, ch chan<- struct{}) (bool, error) {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("acquire listener connection: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenerCloseTimeout)
		defer cancel()
		_ = conn.Conn().Close(closeCtx)
		conn.Release()
	}()

	listenSQL := "LISTEN " + pgx.Identifier{l.channel}.Sanitize()
	if _, err = conn.Exec(ctx, listenSQL); err != nil {
		return false, fmt.Errorf("subscribe to channel %s: %w", l.channel, err)
	}

	l.log.Info("Outbox listener subscribed", "channel", l.channel)
	notifySignal(ch)

	for {
		if _, err = conn.Conn().WaitForNotification(ctx); err != nil {
			return true, fmt.Errorf("wait for notification: %w", err)
		}
		notifySignal(ch)
	}
}

func notifySignal(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
