package outbox

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	defaultCleanupInterval  = time.Hour
	defaultCleanupBatchSize = 1000
)

type CleanupStore interface {
	DeleteProcessedOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error)
}

type CleanerOption func(*Cleaner)

func WithCleanerClock(now func() time.Time) CleanerOption {
	return func(c *Cleaner) {
		c.now = now
	}
}

type Cleaner struct {
	log          *slog.Logger
	store        CleanupStore
	retention    time.Duration
	interval     time.Duration
	batchSize    int
	batchTimeout time.Duration
	now          func() time.Time

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	stopped bool
}

func NewCleaner(
	log *slog.Logger,
	store CleanupStore,
	retention time.Duration,
	interval time.Duration,
	batchSize int,
	batchTimeout time.Duration,
	opts ...CleanerOption,
) *Cleaner {
	if interval <= 0 {
		interval = defaultCleanupInterval
	}
	if batchSize <= 0 {
		batchSize = defaultCleanupBatchSize
	}
	if batchTimeout <= 0 {
		batchTimeout = defaultBatchTimeout
	}

	c := &Cleaner{
		log:          log,
		store:        store,
		retention:    retention,
		interval:     interval,
		batchSize:    batchSize,
		batchTimeout: batchTimeout,
		now:          time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	return c
}

func (c *Cleaner) Start(ctx context.Context) error {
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

	if c.retention <= 0 {
		<-runCtx.Done()
		return nil
	}

	c.log.Info("Starting outbox cleaner",
		"retention", c.retention,
		"interval", c.interval,
		"batch_size", c.batchSize,
	)

	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	c.sweep(runCtx)

	for {
		select {
		case <-runCtx.Done():
			c.log.Info("Outbox cleaner stopped")
			return nil
		case <-ticker.C:
			c.sweep(runCtx)
		}
	}
}

func (c *Cleaner) Shutdown(ctx context.Context) error {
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

func (c *Cleaner) sweep(ctx context.Context) {
	cutoff := c.now().Add(-c.retention)
	var totalDeleted int64

	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(ctx, c.batchTimeout)
		deleted, err := c.store.DeleteProcessedOlderThan(batchCtx, cutoff, c.batchSize)
		cancel()

		if err != nil {
			if ctx.Err() != nil {
				return
			}
			c.log.Error("Outbox cleanup batch failed",
				"error", err.Error(),
				"deleted_so_far", totalDeleted,
			)
			return
		}

		totalDeleted += deleted
		if deleted < int64(c.batchSize) {
			break
		}
	}

	if totalDeleted > 0 {
		c.log.Info("Outbox processed rows cleaned",
			"deleted", totalDeleted,
			"cutoff", cutoff,
		)
	}
}
