package stream

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type PublisherImpl struct {
	client     redis.UniversalClient
	streamName string
}

func NewPublisherImpl(
	client redis.UniversalClient,
	streamName string,
) *PublisherImpl {
	return &PublisherImpl{
		client:     client,
		streamName: streamName,
	}
}

func (p *PublisherImpl) Publish(ctx context.Context, data map[string]any) error {
	_, err := p.client.XAdd(ctx, &redis.XAddArgs{
		Stream: p.streamName,
		Values: data,
		MaxLen: 10000,
		Approx: true,
	}).Result()
	return err
}

func (p *PublisherImpl) PublishEvent(ctx context.Context, eventType string, payload any) error {
	data := map[string]any{
		"event":   eventType,
		"payload": payload,
		"time":    time.Now().Unix(),
	}
	return p.Publish(ctx, data)
}
