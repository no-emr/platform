// Package kafka implements pkg/bus on Kafka (segmentio/kafka-go).
package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"
	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/tlsconfig"
)

// Producer implements bus.Publisher
type Producer struct {
	writer *kafka.Writer
}

var _ bus.Publisher = (*Producer)(nil)

// NewProducer creates a Kafka producer
func NewProducer(cfg config.KafkaConfig) (*Producer, error) {
	var compression kafka.Compression
	switch cfg.Compression {
	case "snappy":
		compression = kafka.Snappy
	case "gzip":
		compression = kafka.Gzip
	case "lz4":
		compression = kafka.Lz4
	case "zstd":
		compression = kafka.Zstd
	case "none", "":
		compression = 0
	default:
		return nil, fmt.Errorf("unsupported compression type: %s", cfg.Compression)
	}

	tlsCfg, err := tlsconfig.Client(cfg.TLS)
	if err != nil {
		return nil, fmt.Errorf("kafka tls: %w", err)
	}
	var transport kafka.RoundTripper
	if tlsCfg != nil {
		transport = &kafka.Transport{TLS: tlsCfg}
	}

	return &Producer{writer: &kafka.Writer{
		Transport:    transport,
		Addr:         kafka.TCP(cfg.Brokers...),
		Balancer:     &kafka.Hash{}, // same key, same partition: per-key order
		MaxAttempts:  3,
		BatchSize:    cfg.BatchSize,
		BatchTimeout: cfg.BatchTimeout,
		Compression:  compression,
		RequiredAcks: kafka.RequiredAcks(cfg.RequiredAcks),
		Async:        false,
	}}, nil
}

// Publish sends a single message to topic
func (p *Producer) Publish(ctx context.Context, topic string, key, value []byte) error {
	return p.PublishBatch(ctx, topic, []bus.Message{{Key: key, Value: value}})
}

// PublishBatch sends messages to topic
func (p *Producer) PublishBatch(ctx context.Context, topic string, messages []bus.Message) error {
	if len(messages) == 0 {
		return nil
	}
	now := time.Now()
	out := make([]kafka.Message, len(messages))
	for i, m := range messages {
		out[i] = kafka.Message{Topic: topic, Key: m.Key, Value: m.Value, Time: now, Headers: headers(m.Attributes)}
	}
	if err := p.writer.WriteMessages(ctx, out...); err != nil {
		logger.ErrorCtx(ctx, "failed to publish to kafka", zap.String("topic", topic), zap.Int("count", len(messages)), zap.Error(err))
		return fmt.Errorf("publish to topic %s: %w", topic, err)
	}
	logger.DebugCtx(ctx, "published to kafka", zap.String("topic", topic), zap.Int("count", len(messages)))
	return nil
}

// Close closes the producer
func (p *Producer) Close() error {
	if p.writer != nil {
		return p.writer.Close()
	}
	return nil
}

func headers(attrs map[string]string) []kafka.Header {
	if len(attrs) == 0 {
		return nil
	}
	h := make([]kafka.Header, 0, len(attrs))
	for k, v := range attrs {
		h = append(h, kafka.Header{Key: k, Value: []byte(v)})
	}
	return h
}

func attributes(h []kafka.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	attrs := make(map[string]string, len(h))
	for _, x := range h {
		attrs[x.Key] = string(x.Value)
	}
	return attrs
}
