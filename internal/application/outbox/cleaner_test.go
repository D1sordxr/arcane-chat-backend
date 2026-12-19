package outbox_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox"
)

type stubCleanupStore struct {
	fn func(ctx context.Context, cutoff time.Time, limit int) (int64, error)
}

func (s *stubCleanupStore) DeleteProcessedOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	return s.fn(ctx, cutoff, limit)
}

func TestCleanerDrainsBatchesUntilPartial(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	wantCutoff := fixedNow.Add(-24 * time.Hour)

	var calls atomic.Int32
	drained := make(chan struct{})

	store := &stubCleanupStore{
		fn: func(_ context.Context, cutoff time.Time, limit int) (int64, error) {
			if !cutoff.Equal(wantCutoff) {
				t.Errorf("cutoff = %v, want %v", cutoff, wantCutoff)
			}
			if limit != 50 {
				t.Errorf("limit = %d, want 50", limit)
			}
			switch calls.Add(1) {
			case 1, 2:
				return 50, nil
			case 3:
				close(drained)
				return 12, nil
			default:
				return 0, nil
			}
		},
	}

	cleaner := outbox.NewCleaner(
		discardLogger(),
		store,
		24*time.Hour,
		time.Hour,
		50,
		time.Second,
		outbox.WithCleanerClock(func() time.Time { return fixedNow }),
	)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- cleaner.Start(ctx)
	}()

	select {
	case <-drained:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for cleaner drain")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("DeleteProcessedOlderThan calls = %d, want 3", got)
	}
}

func TestCleanerRetriesOnNextTickAfterError(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	retried := make(chan struct{})

	store := &stubCleanupStore{
		fn: func(context.Context, time.Time, int) (int64, error) {
			switch calls.Add(1) {
			case 1:
				return 0, errors.New("db busy")
			case 2:
				close(retried)
				return 0, nil
			default:
				return 0, nil
			}
		},
	}

	cleaner := outbox.NewCleaner(discardLogger(), store, time.Hour, 15*time.Millisecond, 100, time.Second)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- cleaner.Start(ctx)
	}()

	select {
	case <-retried:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for cleanup retry")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start() err = %v, want nil", err)
	}
}

func TestCleanerShutdownStopsLoop(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	var once atomic.Bool

	store := &stubCleanupStore{
		fn: func(context.Context, time.Time, int) (int64, error) {
			if once.CompareAndSwap(false, true) {
				close(started)
			}
			return 0, nil
		},
	}

	cleaner := outbox.NewCleaner(discardLogger(), store, time.Hour, time.Hour, 100, time.Second)

	done := make(chan error, 1)
	go func() {
		done <- cleaner.Start(t.Context())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for cleaner start")
	}

	shutdownCtx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	if err := cleaner.Shutdown(shutdownCtx); err != nil {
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
