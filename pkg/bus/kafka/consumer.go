package kafka

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/tlsconfig"
)

// reader is the part of kafka.Reader the consumer uses
type reader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

// Consumer implements bus.Subscriber. A failed message is retried in place with
// backoff; after the last attempt, or at once when the error is bus.Permanent,
// it is published to the dead-letter topic.
// Offsets are committed only up to the lowest message still in flight, so a
// crash redelivers unfinished messages instead of skipping them.
type Consumer struct {
	reader      reader
	deadLetter  bus.Publisher
	retry       bus.RetryPolicy
	topic       string
	consumer    string
	workerCount int
	offsets     *offsetTracker
	sleep       func(ctx context.Context, d time.Duration) error
}

var _ bus.Subscriber = (*Consumer)(nil)

// NewConsumer creates a consumer of topic in the consumer group. deadLetter
// receives messages that exhaust the retry policy.
func NewConsumer(cfg config.KafkaConfig, topic, group string, workerCount int, retry bus.RetryPolicy, deadLetter bus.Publisher) (*Consumer, error) {
	if topic == "" {
		return nil, fmt.Errorf("topic is required")
	}
	if group == "" {
		return nil, fmt.Errorf("consumer group is required")
	}
	tlsCfg, err := tlsconfig.Client(cfg.TLS)
	if err != nil {
		return nil, fmt.Errorf("kafka tls: %w", err)
	}
	var dialer *kafka.Dialer
	if tlsCfg != nil {
		dialer = &kafka.Dialer{Timeout: 10 * time.Second, DualStack: true, TLS: tlsCfg}
	}
	r := kafka.NewReader(kafka.ReaderConfig{
		Dialer:         dialer,
		Brokers:        cfg.Brokers,
		GroupID:        group,
		Topic:          topic,
		MinBytes:       cfg.MinBytes,
		MaxBytes:       cfg.MaxBytes,
		MaxWait:        cfg.MaxWait,
		StartOffset:    kafka.FirstOffset,
		CommitInterval: 0, // commit synchronously after processing
	})
	return newConsumer(r, topic, group, workerCount, retry, deadLetter), nil
}

func newConsumer(r reader, topic, group string, workerCount int, retry bus.RetryPolicy, deadLetter bus.Publisher) *Consumer {
	if workerCount <= 0 {
		workerCount = 1
	}
	if retry.MaxDeliveryAttempts <= 0 {
		retry.MaxDeliveryAttempts = 1
	}
	if retry.DeadLetterTopic == "" {
		retry.DeadLetterTopic = bus.TopicDeadLetter
	}
	return &Consumer{
		reader:      r,
		deadLetter:  deadLetter,
		retry:       retry,
		topic:       topic,
		consumer:    group,
		workerCount: workerCount,
		offsets:     newOffsetTracker(),
		sleep:       sleepCtx,
	}
}

// Start consumes until ctx is cancelled
func (c *Consumer) Start(ctx context.Context, handler bus.Handler) error {
	logger.Info("starting kafka consumer", zap.String("topic", c.topic), zap.String("group", c.consumer), zap.Int("workers", c.workerCount))
	// One queue per worker; a key always goes to the same worker, so messages
	// with one key are handled in order
	queues := make([]chan kafka.Message, c.workerCount)
	for i := range queues {
		queues[i] = make(chan kafka.Message, 2)
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		defer func() {
			for _, q := range queues {
				close(q)
			}
		}()
		return c.fetch(ctx, queues)
	})
	for _, q := range queues {
		g.Go(func() error { return c.work(ctx, q, handler) })
	}
	err := g.Wait()
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("kafka consumer stopped with error", zap.String("topic", c.topic), zap.Error(err))
		return err
	}
	logger.Info("kafka consumer stopped", zap.String("topic", c.topic))
	return nil
}

func (c *Consumer) fetch(ctx context.Context, queues []chan kafka.Message) error {
	next := 0
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logger.Error("failed to fetch message from kafka", zap.String("topic", c.topic), zap.Error(err))
			if err := c.sleep(ctx, time.Second); err != nil {
				return err
			}
			continue
		}
		c.offsets.add(msg.Partition, msg.Offset)
		var q chan kafka.Message
		if len(msg.Key) > 0 {
			h := fnv.New32a()
			_, _ = h.Write(msg.Key)
			q = queues[h.Sum32()%uint32(len(queues))]
		} else {
			q = queues[next%len(queues)]
			next++
		}
		select {
		case q <- msg:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Consumer) work(ctx context.Context, in <-chan kafka.Message, handler bus.Handler) error {
	for msg := range in {
		if !c.deliver(ctx, msg, handler) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue // left uncommitted: redelivered after a restart or rebalance
		}
		if commit, ok := c.offsets.complete(msg.Partition, msg.Offset); ok {
			if err := c.reader.CommitMessages(ctx, kafka.Message{Topic: msg.Topic, Partition: msg.Partition, Offset: commit}); err != nil {
				logger.Error("failed to commit kafka offset", zap.String("topic", c.topic), zap.Int("partition", msg.Partition), zap.Int64("offset", commit), zap.Error(err))
			}
		}
	}
	return nil
}

// deliver runs the handler with retries and dead-letters the message after
// the last attempt or a permanent error. It reports whether the message is finished (handled or
// dead-lettered) and may be committed.
func (c *Consumer) deliver(ctx context.Context, msg kafka.Message, handler bus.Handler) bool {
	m := bus.Message{
		ID:         fmt.Sprintf("%s/%d/%d", msg.Topic, msg.Partition, msg.Offset),
		Key:        msg.Key,
		Value:      msg.Value,
		Attributes: attributes(msg.Headers),
	}
	for attempt := 1; ; attempt++ {
		m.DeliveryAttempt = attempt
		start := time.Now()
		err := handler(ctx, m)
		if err == nil {
			logger.Debug("message processed", zap.String("topic", c.topic), zap.String("message_id", m.ID), zap.Duration("duration", time.Since(start)))
			return true
		}
		logger.Warn("message processing failed",
			zap.String("topic", c.topic), zap.String("message_id", m.ID), zap.Int("attempt", attempt), zap.Error(err))
		if ctx.Err() != nil {
			return false
		}
		if attempt >= c.retry.MaxDeliveryAttempts || bus.IsPermanent(err) {
			return c.deadLetterMessage(ctx, m, attempt)
		}
		if err := c.sleep(ctx, c.retry.Backoff(attempt)); err != nil {
			return false
		}
	}
}

func (c *Consumer) deadLetterMessage(ctx context.Context, m bus.Message, attempts int) bool {
	if c.deadLetter == nil || c.topic == c.retry.DeadLetterTopic {
		logger.Error("message dropped (no dead-letter topic)", zap.String("topic", c.topic), zap.String("message_id", m.ID), zap.Int("attempts", attempts))
		return true
	}
	attrs := make(map[string]string, len(m.Attributes)+3)
	for k, v := range m.Attributes {
		attrs[k] = v
	}
	attrs[bus.AttrSourceTopic] = c.topic
	attrs[bus.AttrConsumer] = c.consumer
	attrs[bus.AttrAttempts] = strconv.Itoa(attempts)
	if err := c.deadLetter.PublishBatch(ctx, c.retry.DeadLetterTopic, []bus.Message{{Key: m.Key, Value: m.Value, Attributes: attrs}}); err != nil {
		logger.Error("failed to dead-letter message", zap.String("topic", c.topic), zap.String("message_id", m.ID), zap.Error(err))
		return false
	}
	logger.Error("message dead-lettered", zap.String("topic", c.topic), zap.String("message_id", m.ID), zap.Int("attempts", attempts))
	return true
}

// Close closes the reader
func (c *Consumer) Close() error {
	return c.reader.Close()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// offsetTracker commits a partition only up to its lowest unfinished offset.
// Workers finish out of order; committing a later offset first would mark the
// earlier, still-running message as consumed.
type offsetTracker struct {
	mu    sync.Mutex
	parts map[int]*partitionOffsets
}

type partitionOffsets struct {
	queue []int64 // fetched, uncommitted offsets in fetch order
	done  map[int64]bool
}

func newOffsetTracker() *offsetTracker {
	return &offsetTracker{parts: make(map[int]*partitionOffsets)}
}

// add records a fetched offset. An offset at or below the last one fetched
// means the partition was reassigned and re-read from its committed offset.
func (t *offsetTracker) add(partition int, offset int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.parts[partition]
	if p == nil || (len(p.queue) > 0 && offset <= p.queue[len(p.queue)-1]) {
		p = &partitionOffsets{done: make(map[int64]bool)}
		t.parts[partition] = p
	}
	p.queue = append(p.queue, offset)
}

// complete marks an offset finished and returns the highest offset that can
// now be committed
func (t *offsetTracker) complete(partition int, offset int64) (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.parts[partition]
	if p == nil {
		return 0, false
	}
	p.done[offset] = true
	var commit int64
	ok := false
	for len(p.queue) > 0 && p.done[p.queue[0]] {
		commit, ok = p.queue[0], true
		delete(p.done, p.queue[0])
		p.queue = p.queue[1:]
	}
	return commit, ok
}
