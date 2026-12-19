//go:build integration

package integration_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	logging "github.com/D1sordxr/packages/log"
	"github.com/google/uuid"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
)

func TestOutboxSaveNotifiesListenerOnCommitOnly(t *testing.T) {
	resetState(t)

	txMgr, _, _, _, outboxStore := newStores()
	listener := postgres.NewOutboxListener(infra.pool, logging.Discard(), postgres.OutboxNotifyChannel)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	wakeups := listener.Listen(ctx)

	select {
	case <-wakeups:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for initial listener subscription signal")
	}

	rollbackErr := errors.New("force rollback")
	err := txMgr.WithTransaction(t.Context(), func(txCtx context.Context) error {
		rec := domainOutbox.Outbox{
			OutboxID:   uuid.New(),
			EntityName: domainOutbox.EntityMessage,
			Status:     domainOutbox.StatusPending,
			Payload:    []byte(`{"rollback":true}`),
		}
		if saveErr := outboxStore.Save(txCtx, rec); saveErr != nil {
			return saveErr
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("WithTransaction rollback err = %v, want %v", err, rollbackErr)
	}

	select {
	case <-wakeups:
		t.Fatal("received notification for rolled-back transaction")
	case <-time.After(150 * time.Millisecond):
	}

	if err = txMgr.WithTransaction(t.Context(), func(txCtx context.Context) error {
		rec := domainOutbox.Outbox{
			OutboxID:   uuid.New(),
			EntityName: domainOutbox.EntityMessage,
			Status:     domainOutbox.StatusPending,
			Payload:    []byte(`{"commit":true}`),
		}
		return outboxStore.Save(txCtx, rec)
	}); err != nil {
		t.Fatalf("WithTransaction commit err = %v", err)
	}

	select {
	case <-wakeups:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for pg_notify signal after commit")
	}
}

func TestOutboxDeleteProcessedOlderThanRespectsBatchAndStatus(t *testing.T) {
	resetState(t)

	_, _, _, _, outboxStore := newStores()

	oldProcessed1 := uuid.New()
	oldProcessed2 := uuid.New()
	freshProcessed := uuid.New()
	oldPending := uuid.New()

	for _, tc := range []struct {
		id     uuid.UUID
		status domainOutbox.Status
		age    time.Duration
	}{
		{oldProcessed1, domainOutbox.StatusProcessed, 48 * time.Hour},
		{oldProcessed2, domainOutbox.StatusProcessed, 36 * time.Hour},
		{freshProcessed, domainOutbox.StatusProcessed, time.Hour},
		{oldPending, domainOutbox.StatusPending, 48 * time.Hour},
	} {
		ts := time.Now().UTC().Add(-tc.age)
		if _, err := infra.pool.Exec(
			t.Context(),
			`INSERT INTO outbox (id, entity_name, status, payload, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $5)`,
			tc.id,
			domainOutbox.EntityMessage,
			tc.status,
			[]byte(`{}`),
			ts,
		); err != nil {
			t.Fatalf("seed outbox row %s: %v", tc.id, err)
		}
	}

	cutoff := time.Now().UTC().Add(-24 * time.Hour)

	deleted, err := outboxStore.DeleteProcessedOlderThan(t.Context(), cutoff, 1)
	if err != nil {
		t.Fatalf("first DeleteProcessedOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("first deleted = %d, want 1", deleted)
	}

	deleted, err = outboxStore.DeleteProcessedOlderThan(t.Context(), cutoff, 10)
	if err != nil {
		t.Fatalf("second DeleteProcessedOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("second deleted = %d, want 1", deleted)
	}

	deleted, err = outboxStore.DeleteProcessedOlderThan(t.Context(), cutoff, 10)
	if err != nil {
		t.Fatalf("third DeleteProcessedOlderThan: %v", err)
	}
	if deleted != 0 {
		t.Fatalf("third deleted = %d, want 0", deleted)
	}

	var remaining []uuid.UUID
	rows, err := infra.pool.Query(t.Context(), `SELECT id FROM outbox`)
	if err != nil {
		t.Fatalf("query remaining outbox: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			t.Fatalf("scan remaining id: %v", err)
		}
		remaining = append(remaining, id)
	}
	if err = rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}

	if len(remaining) != 2 {
		t.Fatalf("remaining rows = %d, want 2 (%v)", len(remaining), remaining)
	}

	if !slices.Contains(remaining, freshProcessed) || !slices.Contains(remaining, oldPending) {
		t.Errorf("remaining = %v, want freshProcessed (%s) and oldPending (%s)", remaining, freshProcessed, oldPending)
	}
}
