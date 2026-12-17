//go:build integration

package integration_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
)

type streamHandlerFunc func(ctx context.Context, event stream.Event) error

func (f streamHandlerFunc) HandleEvent(ctx context.Context, event stream.Event) error {
	return f(ctx, event)
}

func TestRedisStreamFanoutAcrossTwoReplicasSkipsHistoricalEntries(t *testing.T) {
	resetState(t)

	ctx := t.Context()
	const streamName = "chat:events:test"

	pub := stream.NewOutboxPublisher(infra.redisClient, streamName, 1000)

	historicalID := uuid.New()
	published, err := pub.PublishBatch(ctx, []domainOutbox.Outbox{{
		OutboxID:   historicalID,
		EntityName: domainOutbox.EntityMessage,
		Payload:    []byte(`{"id":0}`),
	}})
	if err != nil || !slices.Equal(published, []uuid.UUID{historicalID}) {
		t.Fatalf("PublishBatch(historical) = (%v, %v)", published, err)
	}

	replica1Ch := make(chan stream.Event, 4)
	replica2Ch := make(chan stream.Event, 4)

	opts := stream.ConsumerOptions{
		Block:      50 * time.Millisecond,
		Count:      32,
		RetryDelay: 20 * time.Millisecond,
	}

	c1 := stream.NewConsumer(
		slog.New(slog.DiscardHandler),
		infra.redisClient,
		streamName,
		streamHandlerFunc(func(_ context.Context, ev stream.Event) error {
			replica1Ch <- ev
			return nil
		}),
		opts,
	)
	c2 := stream.NewConsumer(
		slog.New(slog.DiscardHandler),
		infra.redisClient,
		streamName,
		streamHandlerFunc(func(_ context.Context, ev stream.Event) error {
			replica2Ch <- ev
			return nil
		}),
		opts,
	)

	c1Done := make(chan error, 1)
	c2Done := make(chan error, 1)
	go func() { c1Done <- c1.Start(ctx) }()
	go func() { c2Done <- c2.Start(ctx) }()

	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = c1.Shutdown(shutdownCtx)
		_ = c2.Shutdown(shutdownCtx)
		if err := <-c1Done; err != nil {
			t.Errorf("c1.Start: %v", err)
		}
		if err := <-c2Done; err != nil {
			t.Errorf("c2.Start: %v", err)
		}
	})

	time.Sleep(80 * time.Millisecond)

	liveID1, liveID2 := uuid.New(), uuid.New()
	published, err = pub.PublishBatch(ctx, []domainOutbox.Outbox{
		{OutboxID: liveID1, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":1}`)},
		{OutboxID: liveID2, EntityName: domainOutbox.EntityChatMemberAdded, Payload: []byte(`{"chat_id":"c1","user_id":"u1"}`)},
	})
	if err != nil || !slices.Equal(published, []uuid.UUID{liveID1, liveID2}) {
		t.Fatalf("PublishBatch(live) = (%v, %v)", published, err)
	}

	wantIDs := []string{liveID1.String(), liveID2.String()}
	for replicaIdx, ch := range []chan stream.Event{replica1Ch, replica2Ch} {
		gotIDs := make([]string, 0, 2)
		for range 2 {
			select {
			case ev := <-ch:
				gotIDs = append(gotIDs, ev.OutboxID)
			case <-time.After(3 * time.Second):
				t.Fatalf("replica %d timed out waiting for events; got %v", replicaIdx+1, gotIDs)
			}
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Errorf("replica %d got %v, want %v", replicaIdx+1, gotIDs, wantIDs)
		}
	}
}
