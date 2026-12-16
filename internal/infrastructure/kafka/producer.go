package kafka

import (
	"context"

	"github.com/segmentio/kafka-go"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/broker/entity"
	cfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/kafka"
)

type Producer struct {
	Topic  string
	Writer *kafka.Writer
}

func NewProducer(config *cfg.Config) *Producer {
	writer := &kafka.Writer{
		Addr:     kafka.TCP(config.Brokers...),
		Balancer: &kafka.LeastBytes{},
	}

	return &Producer{
		Topic:  config.Topic,
		Writer: writer,
	}
}

func (p *Producer) Publish(ctx context.Context, message entity.Message) error {
	return p.Writer.WriteMessages(ctx, kafka.Message{
		Topic: p.Topic,
		Key:   message.Key,
		Value: message.Value,
	})
}

func (p *Producer) Shutdown(_ context.Context) error {
	return p.Writer.Close()
}

func (p *Producer) Start(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
