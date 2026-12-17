package stream

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultReadBlock  = 5 * time.Second
	defaultReadCount  = 100
	defaultRetryDelay = 500 * time.Millisecond
)

type Event struct {
	StreamID string
	OutboxID string
	Entity   string
	Payload  []byte
}

type EventHandler interface {
	HandleEvent(ctx context.Context, event Event) error
}

type ConsumerOptions struct {
	Block      time.Duration
	Count      int64
	RetryDelay time.Duration
}

func (o ConsumerOptions) withDefaults() ConsumerOptions {
	if o.Block <= 0 {
		o.Block = defaultReadBlock
	}
	if o.Count <= 0 {
		o.Count = defaultReadCount
	}
	if o.RetryDelay <= 0 {
		o.RetryDelay = defaultRetryDelay
	}

	return o
}

type Consumer struct {
	log     *slog.Logger
	client  redis.UniversalClient
	stream  string
	handler EventHandler
	opts    ConsumerOptions

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	stopped bool
}

func NewConsumer(
	log *slog.Logger,
	client redis.UniversalClient,
	stream string,
	handler EventHandler,
	opts ConsumerOptions,
) *Consumer {
	return &Consumer{
		log:     log,
		client:  client,
		stream:  stream,
		handler: handler,
		opts:    opts.withDefaults(),
	}
}

func (c *Consumer) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)

	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		cancel()
		return nil
	}
	done := make(chan struct{})
	c.cancel = cancel
	c.done = done
	c.mu.Unlock()

	defer func() {
		cancel()
		close(done)
	}()

	c.log.Info("Starting Redis stream fan-out consumer",
		"stream", c.stream,
		"block", c.opts.Block,
		"count", c.opts.Count,
	)

	lastID, ok := c.resolveStartID(runCtx)
	if !ok {
		c.log.Info("Redis stream fan-out consumer stopped")
		return nil
	}

	c.log.Info("Redis stream fan-out cursor initialized",
		"stream", c.stream,
		"last_id", lastID,
	)

	for runCtx.Err() == nil {
		streams, err := c.client.XRead(runCtx, &redis.XReadArgs{
			Streams: []string{c.stream, lastID},
			Count:   c.opts.Count,
			Block:   c.opts.Block,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			if runCtx.Err() != nil {
				break
			}
			c.log.Error("Redis XREAD failed",
				"stream", c.stream,
				"last_id", lastID,
				"error", err.Error(),
			)
			if !c.waitRetry(runCtx) {
				break
			}
			continue
		}

		for _, xStream := range streams {
			for _, msg := range xStream.Messages {
				lastID = msg.ID
				event := Event{
					StreamID: msg.ID,
					OutboxID: stringField(msg.Values, FieldID),
					Entity:   stringField(msg.Values, FieldEntity),
					Payload:  bytesField(msg.Values, FieldPayload),
				}
				if err := c.handler.HandleEvent(runCtx, event); err != nil {
					c.log.Error("Failed to handle stream event",
						"stream", c.stream,
						"stream_id", event.StreamID,
						"outbox_id", event.OutboxID,
						"entity", event.Entity,
						"error", err.Error(),
					)
				}
			}
		}
	}

	c.log.Info("Redis stream fan-out consumer stopped")
	return nil
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	c.stopped = true
	cancel := c.cancel
	done := c.done
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if done == nil {
		return nil
	}

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Consumer) resolveStartID(ctx context.Context) (string, bool) {
	for ctx.Err() == nil {
		entries, err := c.client.XRevRangeN(ctx, c.stream, "+", "-", 1).Result()
		if err == nil {
			if len(entries) > 0 {
				return entries[0].ID, true
			}
			return "0-0", true
		}
		if ctx.Err() != nil {
			return "", false
		}
		c.log.Error("Failed to resolve Redis stream tail",
			"stream", c.stream,
			"error", err.Error(),
		)
		if !c.waitRetry(ctx) {
			return "", false
		}
	}

	return "", false
}

func (c *Consumer) waitRetry(ctx context.Context) bool {
	timer := time.NewTimer(c.opts.RetryDelay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func stringField(values map[string]any, key string) string {
	v, ok := values[key]
	if !ok {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	default:
		return ""
	}
}

func bytesField(values map[string]any, key string) []byte {
	v, ok := values[key]
	if !ok {
		return nil
	}
	switch b := v.(type) {
	case []byte:
		return b
	case string:
		return []byte(b)
	default:
		return nil
	}
}
