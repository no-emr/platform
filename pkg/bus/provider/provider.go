// Package provider opens the message bus selected by BUS_PROVIDER: postgres
// (the default: tables in the platform's database, no broker) or kafka.
// Another transport is a pkg/bus.Publisher/Subscriber implementation plus a
// case here.
package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/bus/kafka"
	"github.com/no-emr/platform/pkg/bus/postgres"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
)

// RetryPolicy is the bus retry policy from configuration
func RetryPolicy(cfg *config.Config) bus.RetryPolicy {
	return bus.RetryPolicy{
		MaxDeliveryAttempts: cfg.Bus.MaxDeliveryAttempts,
		MinBackoff:          cfg.Bus.RetryMinBackoff,
		MaxBackoff:          cfg.Bus.RetryMaxBackoff,
		DeadLetterTopic:     cfg.Bus.DeadLetterTopic,
	}
}

// Describe names the bus for startup logs (no credentials)
func Describe(cfg *config.Config) string {
	if cfg.Bus.Provider == "postgres" {
		return "postgres (the platform database)"
	}
	return fmt.Sprintf("%s:%v", cfg.Bus.Provider, cfg.Kafka.Brokers)
}

// NewPublisher opens a publisher
func NewPublisher(ctx context.Context, cfg *config.Config) (bus.Publisher, error) {
	switch cfg.Bus.Provider {
	case "kafka":
		return kafka.NewProducer(cfg.Kafka)
	case "postgres":
		conn, err := db.NewPostgres(cfg.Database)
		if err != nil {
			return nil, fmt.Errorf("bus database: %w", err)
		}
		return postgres.NewPublisher(conn, conn.Close), nil
	default:
		return nil, fmt.Errorf("unknown BUS_PROVIDER %q", cfg.Bus.Provider)
	}
}

// NewSubscriber opens a subscriber for consumer on topic with up to workers
// messages in flight
func NewSubscriber(ctx context.Context, cfg *config.Config, topic, consumer string, workers int) (bus.Subscriber, error) {
	switch cfg.Bus.Provider {
	case "kafka":
		group := cfg.Kafka.ConsumerGroup
		if group == "" {
			group = consumer
		}
		deadLetter, err := kafka.NewProducer(cfg.Kafka)
		if err != nil {
			return nil, err
		}
		c, err := kafka.NewConsumer(cfg.Kafka, topic, group, workers, RetryPolicy(cfg), deadLetter)
		if err != nil {
			_ = deadLetter.Close()
			return nil, err
		}
		return &withDeadLetter{Subscriber: c, deadLetter: deadLetter}, nil
	case "postgres":
		conn, err := db.NewPostgres(cfg.Database)
		if err != nil {
			return nil, fmt.Errorf("bus database: %w", err)
		}
		s, err := postgres.NewSubscriber(ctx, conn, topic, consumer, RetryPolicy(cfg),
			postgres.Options{Workers: workers, Poll: cfg.Bus.PollInterval}, conn.Close)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		return s, nil
	default:
		return nil, fmt.Errorf("unknown BUS_PROVIDER %q", cfg.Bus.Provider)
	}
}

// withDeadLetter closes the Kafka consumer's dead-letter producer with it
type withDeadLetter struct {
	bus.Subscriber
	deadLetter bus.Publisher
}

func (w *withDeadLetter) Close() error {
	return errors.Join(w.Subscriber.Close(), w.deadLetter.Close())
}
