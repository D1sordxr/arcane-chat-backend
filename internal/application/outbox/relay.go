package outbox

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	defaultPollInterval = 200 * time.Millisecond
	defaultBatchTimeout = 10 * time.Second
)

type BatchProcessor interface {
	ProcessBatch(ctx context.Context) (int, error)
}

type Notifier interface {
	Listen(ctx context.Context) <-chan struct{}
}

type RelayOption func(*Relay)

func WithNotifier(notifier Notifier) RelayOption {
	return func(r *Relay) {
		r.notifier = notifier
	}
}

type Relay struct {
	log          *slog.Logger
	processor    BatchProcessor
	notifier     Notifier
	batchSize    int
	pollInterval time.Duration
	batchTimeout time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	stopped bool
}

func NewRelay(
	log *slog.Logger,
	processor BatchProcessor,
	batchSize int,
	pollInterval time.Duration,
	batchTimeout time.Duration,
	opts ...RelayOption,
) *Relay {
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	if batchTimeout <= 0 {
		batchTimeout = defaultBatchTimeout
	}

	r := &Relay{
		log:          log,
		processor:    processor,
		batchSize:    batchSize,
		pollInterval: pollInterval,
		batchTimeout: batchTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}

	return r
}

func (r *Relay) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)

	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		cancel()
		return nil
	}
	done := make(chan struct{})
	r.cancel = cancel
	r.done = done
	r.mu.Unlock()

	defer func() {
		cancel()
		close(done)
	}()

	r.log.Info("Starting outbox relay",
		"batch_size", r.batchSize,
		"poll_interval", r.pollInterval,
		"listen_enabled", r.notifier != nil,
	)

	var wakeups <-chan struct{}
	if r.notifier != nil {
		wakeups = r.notifier.Listen(runCtx)
	}

	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	r.drain(runCtx)

	for {
		select {
		case <-runCtx.Done():
			r.log.Info("Outbox relay stopped")
			return nil
		case <-ticker.C:
			r.drain(runCtx)
		case _, ok := <-wakeups:
			if !ok {
				wakeups = nil
				continue
			}
			r.drain(runCtx)
		}
	}
}

func (r *Relay) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	r.stopped = true
	cancel := r.cancel
	done := r.done
	r.mu.Unlock()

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

func (r *Relay) drain(ctx context.Context) {
	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(ctx, r.batchTimeout)
		processed, err := r.processor.ProcessBatch(batchCtx)
		cancel()

		if err != nil {
			if ctx.Err() != nil {
				return
			}
			r.log.Error("Outbox batch failed",
				"error", err.Error(),
				"processed", processed,
			)
			return
		}

		if processed > 0 {
			r.log.Debug("Outbox batch processed", "count", processed)
		}

		if processed < r.batchSize {
			return
		}
	}
}
