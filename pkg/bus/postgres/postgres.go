// Package postgres is the message bus on the platform's own database: the
// default transport, so a host needs no broker. Tables are in
// migrations/018_bus.sql.
//
// Each publish copies the message to every subscription of its topic. A
// consumer claims ready messages with SKIP LOCKED, so several workers and
// processes share a subscription. Only the oldest message of a key is ready,
// which keeps per-key order. A claim is a lease: if the worker dies, the
// message is delivered again when the lease runs out. A handler error delays
// the message by the retry policy's backoff; after MaxDeliveryAttempts, or at
// once for a Permanent error, it moves to the dead-letter topic.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/logger"
	"go.uber.org/zap"
)

// Conn runs statements (implemented by db.PostgresDB)
type Conn interface {
	Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row
}

// Publisher writes messages to bus_message
type Publisher struct {
	conn  Conn
	close func() error
}

// NewPublisher creates a publisher; closeConn, if set, runs on Close
func NewPublisher(conn Conn, closeConn func() error) *Publisher {
	return &Publisher{conn: conn, close: closeConn}
}

// Publish copies one message to every subscription of topic
func (p *Publisher) Publish(ctx context.Context, topic string, key, value []byte) error {
	return p.PublishBatch(ctx, topic, []bus.Message{{Key: key, Value: value}})
}

// PublishBatch publishes messages in order, in one statement each
func (p *Publisher) PublishBatch(ctx context.Context, topic string, messages []bus.Message) error {
	for _, m := range messages {
		if err := publish(ctx, p.conn, topic, m); err != nil {
			return err
		}
	}
	return nil
}

func publish(ctx context.Context, conn Conn, topic string, m bus.Message) error {
	attrs, err := json.Marshal(nonNil(m.Attributes))
	if err != nil {
		return fmt.Errorf("encode attributes: %w", err)
	}
	key := m.Key
	if key == nil {
		key = []byte{}
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO bus_message (topic, consumer, msg_key, value, attributes)
		SELECT topic, consumer, $2, $3, $4::jsonb FROM bus_subscription WHERE topic = $1`,
		topic, key, m.Value, string(attrs)); err != nil {
		return fmt.Errorf("publish to %s: %w", topic, err)
	}
	return nil
}

// Close closes the connection if the publisher owns it
func (p *Publisher) Close() error {
	if p.close != nil {
		return p.close()
	}
	return nil
}

// Subscribe creates the subscription of consumer to topic if it is missing.
// Messages published before it exists are not delivered to it.
func Subscribe(ctx context.Context, conn Conn, topic, consumer string) error {
	if _, err := conn.Exec(ctx, `INSERT INTO bus_subscription (topic, consumer) VALUES ($1, $2) ON CONFLICT DO NOTHING`, topic, consumer); err != nil {
		return fmt.Errorf("subscribe %s to %s: %w", consumer, topic, err)
	}
	return nil
}

// Subscriptions lists which of routes have a subscription
func Subscriptions(ctx context.Context, conn Conn, routes []bus.Route) (map[bus.Route]bool, error) {
	out := map[bus.Route]bool{}
	for _, r := range routes {
		var n int
		if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM bus_subscription WHERE topic = $1 AND consumer = $2`, r.Topic, r.Consumer).Scan(&n); err != nil {
			return nil, fmt.Errorf("read subscriptions: %w", err)
		}
		out[r] = n > 0
	}
	return out, nil
}

// Options tune a subscriber
type Options struct {
	// Workers is how many messages are handled at once
	Workers int
	// Lease is how long a claimed message is held before it is delivered again
	Lease time.Duration
	// Poll is the wait when no message is ready
	Poll time.Duration
}

// Subscriber delivers one subscription's messages
type Subscriber struct {
	conn     Conn
	topic    string
	consumer string
	policy   bus.RetryPolicy
	opts     Options
	close    func() error
}

// NewSubscriber subscribes consumer to topic and returns its subscriber
func NewSubscriber(ctx context.Context, conn Conn, topic, consumer string, policy bus.RetryPolicy, opts Options, closeConn func() error) (*Subscriber, error) {
	if opts.Workers < 1 {
		opts.Workers = 1
	}
	if opts.Lease <= 0 {
		opts.Lease = 10 * time.Minute
	}
	if opts.Poll <= 0 {
		opts.Poll = 250 * time.Millisecond
	}
	if policy.MaxDeliveryAttempts < 1 {
		policy.MaxDeliveryAttempts = 1
	}
	if policy.DeadLetterTopic == "" {
		policy.DeadLetterTopic = bus.TopicDeadLetter
	}
	if err := Subscribe(ctx, conn, topic, consumer); err != nil {
		return nil, err
	}
	return &Subscriber{conn: conn, topic: topic, consumer: consumer, policy: policy, opts: opts, close: closeConn}, nil
}

// claimed is one leased message
type claimed struct {
	id  int64
	msg bus.Message
}

// Start handles messages until ctx is cancelled
func (s *Subscriber) Start(ctx context.Context, handler bus.Handler) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		batch, err := s.claim(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			logger.WarnCtx(ctx, "bus claim failed", zap.String("topic", s.topic), zap.String("consumer", s.consumer))
			batch = nil
		}
		if len(batch) == 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(s.opts.Poll):
			}
			continue
		}
		var wg sync.WaitGroup
		for _, c := range batch {
			wg.Add(1)
			go func(c claimed) {
				defer wg.Done()
				s.handle(ctx, handler, c)
			}(c)
		}
		wg.Wait()
	}
}

// Drain handles ready messages until none is left or ctx ends. Handlers
// run to the end even after ctx ends: it only stops new claims.
func (s *Subscriber) Drain(ctx context.Context, handler bus.Handler) (int, error) {
	handled := 0
	for ctx.Err() == nil {
		batch, err := s.claim(ctx)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			return handled, fmt.Errorf("bus claim: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		var wg sync.WaitGroup
		for _, c := range batch {
			wg.Add(1)
			go func(c claimed) {
				defer wg.Done()
				s.handle(context.WithoutCancel(ctx), handler, c)
			}(c)
		}
		wg.Wait()
		handled += len(batch)
	}
	return handled, nil
}

// claim leases up to Workers ready messages: due, not leased, and each the
// oldest of its key
func (s *Subscriber) claim(ctx context.Context) ([]claimed, error) {
	rows, err := s.conn.Query(ctx, `
		UPDATE bus_message SET attempts = attempts + 1, leased_until = NOW() + make_interval(secs => $4)
		WHERE id IN (
			SELECT m.id FROM bus_message m
			WHERE m.topic = $1 AND m.consumer = $2 AND m.available_at <= NOW()
			  AND (m.leased_until IS NULL OR m.leased_until < NOW())
			  AND (m.msg_key = ''::bytea OR NOT EXISTS (
			      SELECT 1 FROM bus_message e
			      WHERE e.topic = m.topic AND e.consumer = m.consumer AND e.msg_key = m.msg_key AND e.id < m.id))
			ORDER BY m.id LIMIT $3
			FOR UPDATE SKIP LOCKED)
		RETURNING id, msg_key, value, attributes, attempts`,
		s.topic, s.consumer, s.opts.Workers, s.opts.Lease.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []claimed
	for rows.Next() {
		var c claimed
		var attrs []byte
		if err := rows.Scan(&c.id, &c.msg.Key, &c.msg.Value, &attrs, &c.msg.DeliveryAttempt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(attrs, &c.msg.Attributes); err != nil {
			return nil, err
		}
		c.msg.ID = s.topic + "/" + strconv.FormatInt(c.id, 10)
		out = append(out, c)
	}
	return out, rows.Err()
}

// handle runs the handler and settles the message: deleted, delayed or dead-lettered
func (s *Subscriber) handle(ctx context.Context, handler bus.Handler, c claimed) {
	err := handler(ctx, c.msg)
	// Settle even if ctx was cancelled mid-handler; a lost settle is a redelivery
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	switch {
	case err == nil:
		err = s.ack(settle, c.id)
	case bus.IsPermanent(err) || c.msg.DeliveryAttempt >= s.policy.MaxDeliveryAttempts:
		err = s.deadLetter(settle, c)
	default:
		_, err = s.conn.Exec(settle, `UPDATE bus_message SET leased_until = NULL, available_at = NOW() + make_interval(secs => $2) WHERE id = $1`,
			c.id, s.policy.Backoff(c.msg.DeliveryAttempt).Seconds())
	}
	if err != nil {
		// No error text: it may carry message content
		logger.WarnCtx(ctx, "bus settle failed; the message will be delivered again", zap.String("topic", s.topic),
			zap.String("consumer", s.consumer), zap.String("message_id", c.msg.ID))
	}
}

func (s *Subscriber) ack(ctx context.Context, id int64) error {
	_, err := s.conn.Exec(ctx, `DELETE FROM bus_message WHERE id = $1`, id)
	return err
}

// deadLetter copies the message to the dead-letter topic, with where it came
// from and how often it was tried, then deletes it. A crash between the two
// leaves a duplicate on the dead-letter topic, never a loss.
func (s *Subscriber) deadLetter(ctx context.Context, c claimed) error {
	attrs := map[string]string{}
	for k, v := range c.msg.Attributes {
		attrs[k] = v
	}
	attrs[bus.AttrSourceTopic] = s.topic
	attrs[bus.AttrConsumer] = s.consumer
	attrs[bus.AttrAttempts] = strconv.Itoa(c.msg.DeliveryAttempt)
	if err := publish(ctx, s.conn, s.policy.DeadLetterTopic, bus.Message{Key: c.msg.Key, Value: c.msg.Value, Attributes: attrs}); err != nil {
		return err
	}
	logger.WarnCtx(ctx, "message dead-lettered", zap.String("topic", s.topic), zap.String("consumer", s.consumer),
		zap.String("message_id", c.msg.ID), zap.Int("attempts", c.msg.DeliveryAttempt))
	return s.ack(ctx, c.id)
}

// Close closes the connection if the subscriber owns it
func (s *Subscriber) Close() error {
	if s.close != nil {
		return s.close()
	}
	return nil
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
