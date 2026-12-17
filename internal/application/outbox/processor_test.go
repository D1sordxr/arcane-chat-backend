package outbox_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/outbox"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

type fakeTxManager struct {
	committed  int
	rolledBack int
	commitErr  error
}

func (f *fakeTxManager) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	if err := fn(ctx); err != nil {
		f.rolledBack++
		return err
	}
	if f.commitErr != nil {
		f.rolledBack++
		return f.commitErr
	}
	f.committed++
	return nil
}

type fakeStore struct {
	records     []domainOutbox.Outbox
	claimErr    error
	markErr     error
	claimedWith []domainOutbox.EntityName
	claimLimit  int
	markedIDs   []uuid.UUID
	markCalls   int
}

func (f *fakeStore) ClaimPending(_ context.Context, entityNames []domainOutbox.EntityName, limit int) ([]domainOutbox.Outbox, error) {
	f.claimedWith = append([]domainOutbox.EntityName(nil), entityNames...)
	f.claimLimit = limit
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	return f.records, nil
}

func (f *fakeStore) MarkProcessed(_ context.Context, ids []uuid.UUID) error {
	f.markCalls++
	f.markedIDs = append([]uuid.UUID(nil), ids...)
	return f.markErr
}

type fakePublisher struct {
	publishFn func(ctx context.Context, records []domainOutbox.Outbox) ([]uuid.UUID, error)
	calls     int
}

func (f *fakePublisher) PublishBatch(ctx context.Context, records []domainOutbox.Outbox) ([]uuid.UUID, error) {
	f.calls++
	return f.publishFn(ctx, records)
}

func TestProcessorSkipsEmptyBatch(t *testing.T) {
	t.Parallel()

	tx := &fakeTxManager{}
	store := &fakeStore{}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			t.Fatal("PublishBatch should not be called for empty batch")
			return nil, nil
		},
	}

	entities := []domainOutbox.EntityName{domainOutbox.EntityMessage, domainOutbox.EntityChatMemberAdded}
	p := outbox.NewProcessor(store, tx, pub, entities, 50)
	got, err := p.ProcessBatch(context.Background())
	if err != nil {
		t.Fatalf("ProcessBatch() err = %v, want nil", err)
	}
	if got != 0 {
		t.Errorf("ProcessBatch() = %d, want 0", got)
	}
	if !slices.Equal(store.claimedWith, entities) || store.claimLimit != 50 {
		t.Errorf("ClaimPending called with (%v, %d), want (%v, 50)", store.claimedWith, store.claimLimit, entities)
	}
	if store.markCalls != 0 {
		t.Errorf("MarkProcessed calls = %d, want 0", store.markCalls)
	}
	if tx.committed != 1 || tx.rolledBack != 0 {
		t.Errorf("tx committed=%d rolledBack=%d, want 1/0", tx.committed, tx.rolledBack)
	}
}

func TestProcessorPublishesAndMarksBatchProcessed(t *testing.T) {
	t.Parallel()

	id1, id2 := uuid.New(), uuid.New()
	records := []domainOutbox.Outbox{
		{OutboxID: id1, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending, Payload: []byte(`{"id":1}`)},
		{OutboxID: id2, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending, Payload: []byte(`{"id":2}`)},
	}

	tx := &fakeTxManager{}
	store := &fakeStore{records: records}
	pub := &fakePublisher{
		publishFn: func(_ context.Context, got []domainOutbox.Outbox) ([]uuid.UUID, error) {
			if len(got) != 2 {
				t.Fatalf("PublishBatch len = %d, want 2", len(got))
			}
			return []uuid.UUID{id1, id2}, nil
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if err != nil {
		t.Fatalf("ProcessBatch() err = %v, want nil", err)
	}
	if got != 2 {
		t.Errorf("ProcessBatch() = %d, want 2", got)
	}
	if store.markCalls != 1 {
		t.Errorf("MarkProcessed calls = %d, want 1", store.markCalls)
	}
	if !slices.Equal(store.markedIDs, []uuid.UUID{id1, id2}) {
		t.Errorf("markedIDs = %v, want [%s %s]", store.markedIDs, id1, id2)
	}
	if tx.committed != 1 || tx.rolledBack != 0 {
		t.Errorf("tx committed=%d rolledBack=%d, want 1/0", tx.committed, tx.rolledBack)
	}
}

func TestProcessorRollsBackOnPublishFailure(t *testing.T) {
	t.Parallel()

	redisDown := errors.New("connection refused")
	records := []domainOutbox.Outbox{
		{OutboxID: uuid.New(), EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending, Payload: []byte(`{}`)},
	}

	tx := &fakeTxManager{}
	store := &fakeStore{records: records}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			return nil, redisDown
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if !errors.Is(err, redisDown) {
		t.Fatalf("ProcessBatch() err = %v, want %v", err, redisDown)
	}
	if got != 0 {
		t.Errorf("ProcessBatch() = %d, want 0", got)
	}
	if store.markCalls != 0 {
		t.Errorf("MarkProcessed calls = %d, want 0", store.markCalls)
	}
	if tx.committed != 0 || tx.rolledBack != 1 {
		t.Errorf("tx committed=%d rolledBack=%d, want 0/1", tx.committed, tx.rolledBack)
	}
}

func TestProcessorCommitsPartialPublishAndReturnsError(t *testing.T) {
	t.Parallel()

	partialErr := errors.New("OOM command not allowed")
	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()
	records := []domainOutbox.Outbox{
		{OutboxID: id1, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending},
		{OutboxID: id2, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending},
		{OutboxID: id3, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending},
	}

	tx := &fakeTxManager{}
	store := &fakeStore{records: records}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			return []uuid.UUID{id1, id3}, partialErr
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if !errors.Is(err, partialErr) {
		t.Fatalf("ProcessBatch() err = %v, want %v", err, partialErr)
	}
	if got != 2 {
		t.Errorf("ProcessBatch() = %d, want 2", got)
	}
	if !slices.Equal(store.markedIDs, []uuid.UUID{id1, id3}) {
		t.Errorf("markedIDs = %v, want [%s %s]", store.markedIDs, id1, id3)
	}
	if tx.committed != 1 || tx.rolledBack != 0 {
		t.Errorf("tx committed=%d rolledBack=%d, want 1/0", tx.committed, tx.rolledBack)
	}
}

func TestProcessorRollsBackWhenMarkProcessedFails(t *testing.T) {
	t.Parallel()

	markErr := errors.New("deadlock detected")
	id := uuid.New()
	records := []domainOutbox.Outbox{
		{OutboxID: id, EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending},
	}

	tx := &fakeTxManager{}
	store := &fakeStore{records: records, markErr: markErr}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			return []uuid.UUID{id}, nil
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if !errors.Is(err, markErr) {
		t.Fatalf("ProcessBatch() err = %v, want %v", err, markErr)
	}
	if got != 0 {
		t.Errorf("ProcessBatch() = %d, want 0", got)
	}
	if tx.committed != 0 || tx.rolledBack != 1 {
		t.Errorf("tx committed=%d rolledBack=%d, want 0/1", tx.committed, tx.rolledBack)
	}
}

func TestProcessorReturnsClaimError(t *testing.T) {
	t.Parallel()

	claimErr := errors.New("db unavailable")
	tx := &fakeTxManager{}
	store := &fakeStore{claimErr: claimErr}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			t.Fatal("PublishBatch should not be called on claim error")
			return nil, nil
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if !errors.Is(err, claimErr) {
		t.Fatalf("ProcessBatch() err = %v, want %v", err, claimErr)
	}
	if got != 0 {
		t.Errorf("ProcessBatch() = %d, want 0", got)
	}
	if tx.rolledBack != 1 {
		t.Errorf("tx rolledBack = %d, want 1", tx.rolledBack)
	}
}

func TestProcessorRejectsZeroPublishedWithoutError(t *testing.T) {
	t.Parallel()

	records := []domainOutbox.Outbox{
		{OutboxID: uuid.New(), EntityName: domainOutbox.EntityMessage, Status: domainOutbox.StatusPending},
	}

	tx := &fakeTxManager{}
	store := &fakeStore{records: records}
	pub := &fakePublisher{
		publishFn: func(context.Context, []domainOutbox.Outbox) ([]uuid.UUID, error) {
			return nil, nil
		},
	}

	p := outbox.NewProcessor(store, tx, pub, []domainOutbox.EntityName{domainOutbox.EntityMessage}, 100)
	got, err := p.ProcessBatch(context.Background())
	if err == nil {
		t.Fatal("ProcessBatch() err = nil, want error")
	}
	if got != 0 {
		t.Errorf("ProcessBatch() = %d, want 0", got)
	}
	if store.markCalls != 0 {
		t.Errorf("MarkProcessed calls = %d, want 0", store.markCalls)
	}
	if tx.rolledBack != 1 {
		t.Errorf("tx rolledBack = %d, want 1", tx.rolledBack)
	}
}
