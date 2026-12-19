package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox"
)

type stubBatchProcessor struct {
	fn func(ctx context.Context) (int, error)
}

func (s *stubBatchProcessor) ProcessBatch(ctx context.Context) (int, error) {
	return s.fn(ctx)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func TestRelayDrainsUntilPartialBatch(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	drained := make(chan struct{})

	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			switch calls.Add(1) {
			case 1, 2:
				return 2, nil
			case 3:
				close(drained)
				return 1, nil
			default:
				return 0, nil
			}
		},
	}

	relay := outbox.NewRelay(discardLogger(), proc, 2, time.Hour, time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- relay.Start(ctx)
	}()

	select {
	case <-drained:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for drain loop")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("ProcessBatch calls = %d, want 3", got)
	}
}

func TestRelayStopsDrainingOnErrorAndRetriesNextTick(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	retried := make(chan struct{})

	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			switch calls.Add(1) {
			case 1:
				return 0, errors.New("redis unavailable")
			case 2:
				close(retried)
				return 0, nil
			default:
				return 0, nil
			}
		},
	}

	relay := outbox.NewRelay(discardLogger(), proc, 10, 15*time.Millisecond, time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- relay.Start(ctx)
	}()

	select {
	case <-retried:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for retry on next tick")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
	if got := calls.Load(); got < 2 {
		t.Errorf("ProcessBatch calls = %d, want >= 2", got)
	}
}

func TestRelayShutdownStopsLoop(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	var once atomic.Bool

	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			if once.CompareAndSwap(false, true) {
				close(started)
			}
			return 0, nil
		},
	}

	relay := outbox.NewRelay(discardLogger(), proc, 10, time.Hour, time.Second)

	done := make(chan error, 1)
	go func() {
		done <- relay.Start(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for relay to start")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if err := relay.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() err = %v, want nil", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start() err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start() did not return after Shutdown()")
	}
}

func TestRelayShutdownBeforeStart(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			calls.Add(1)
			return 0, nil
		},
	}

	relay := outbox.NewRelay(discardLogger(), proc, 10, time.Hour, time.Second)

	if err := relay.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() err = %v, want nil", err)
	}
	if err := relay.Start(context.Background()); err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("ProcessBatch calls = %d, want 0", got)
	}
}

type stubNotifier struct {
	ch chan struct{}
}

func (s *stubNotifier) Listen(context.Context) <-chan struct{} {
	return s.ch
}

func TestRelayDrainsImmediatelyOnNotifierSignal(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	initialDone := make(chan struct{})
	notifiedDone := make(chan struct{})

	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			switch calls.Add(1) {
			case 1:
				close(initialDone)
				return 0, nil
			case 2:
				close(notifiedDone)
				return 1, nil
			default:
				return 0, nil
			}
		},
	}

	notifier := &stubNotifier{ch: make(chan struct{}, 1)}
	relay := outbox.NewRelay(
		discardLogger(),
		proc,
		10,
		time.Hour,
		time.Second,
		outbox.WithNotifier(notifier),
	)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- relay.Start(ctx)
	}()

	select {
	case <-initialDone:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for initial drain")
	}

	notifier.ch <- struct{}{}

	select {
	case <-notifiedDone:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for notifier-triggered drain")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
}

func TestRelayFallsBackToTickerWhenNotifierCloses(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	polled := make(chan struct{})

	proc := &stubBatchProcessor{
		fn: func(context.Context) (int, error) {
			if calls.Add(1) == 2 {
				close(polled)
			}
			return 0, nil
		},
	}

	ch := make(chan struct{})
	close(ch)
	notifier := &stubNotifier{ch: ch}

	relay := outbox.NewRelay(
		discardLogger(),
		proc,
		10,
		15*time.Millisecond,
		time.Second,
		outbox.WithNotifier(notifier),
	)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- relay.Start(ctx)
	}()

	select {
	case <-polled:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for ticker fallback after notifier closed")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
}
