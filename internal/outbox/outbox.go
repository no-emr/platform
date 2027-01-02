// Package outbox publishes events reliably. A service inserts an event in the
// same transaction as the change it describes, so neither exists without the
// other; the Relay (cmd/dispatcher) then publishes it on the bus and deletes
// it. A crash between the two publishes the event again with the same ID.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
)

// Insert stores an event inside the tenant-scoped transaction of the change it describes
func Insert(ctx context.Context, tx db.Tx, tenantID string, key, payload []byte) error {
	if _, err := tx.Exec(ctx, `INSERT INTO event_outbox (tenant_id, event_key, payload) VALUES ($1, $2, $3)`,
		tenantID, string(key), payload); err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

// Keyed is an event with its bus key
type Keyed interface{ Key() []byte }

// Emit encodes an event and stores it inside the transaction of the change it describes
func Emit(ctx context.Context, tx db.Tx, tenantID string, event Keyed) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return Insert(ctx, tx, tenantID, event.Key(), payload)
}

const (
	batchSize      = 100
	pollInterval   = 500 * time.Millisecond
	maxBackoff     = 30 * time.Second
	publishTimeout = 30 * time.Second
	// relayLock is the advisory lock that lets one relay publish at a time, which keeps events in order
	relayLock = 0x6e6f656d72 // "noemr"
)

// Relay moves events from the outbox to a topic
type Relay struct {
	db        db.DB
	publisher bus.Publisher
	topic     string
}

// NewRelay creates a relay publishing to topic (bus.TopicEvents)
func NewRelay(database db.DB, publisher bus.Publisher, topic string) *Relay {
	return &Relay{db: database, publisher: publisher, topic: topic}
}

// Run relays until ctx is cancelled. Failures are retried with backoff.
func (r *Relay) Run(ctx context.Context) error {
	wait := pollInterval
	for {
		n, err := r.RelayOnce(ctx)
		switch {
		case ctx.Err() != nil:
			return nil
		case err != nil:
			wait = min(wait*2, maxBackoff)
			logger.WarnCtx(ctx, "outbox relay failed; retrying", zap.Duration("retry_in", wait), zap.Error(err))
		case n == batchSize:
			wait = 0
		default:
			wait = pollInterval
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		wait = max(wait, pollInterval)
	}
}

// Drain relays until the outbox is empty, another relay holds it, or ctx
// ends, and returns how many events it published
func (r *Relay) Drain(ctx context.Context) (int, error) {
	total := 0
	for ctx.Err() == nil {
		n, err := r.RelayOnce(ctx)
		total += n
		if err != nil {
			return total, err
		}
		if n < batchSize {
			break
		}
	}
	return total, nil
}

// RelayOnce publishes one batch and returns its size. It returns 0 when the
// outbox is empty or another relay is at work.
func (r *Relay) RelayOnce(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	var ids []int64
	err := db.WithTransaction(ctx, r.db, func(tx db.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(relayLock)).Scan(&locked); err != nil {
			return fmt.Errorf("lock outbox: %w", err)
		}
		if !locked {
			return nil
		}
		var msgs []bus.Message
		var err error
		if ids, msgs, err = readBatch(ctx, tx); err != nil || len(ids) == 0 {
			return err
		}
		if err := r.publisher.PublishBatch(ctx, r.topic, msgs); err != nil {
			return fmt.Errorf("publish outbox events: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM event_outbox WHERE id = ANY($1)`, ids); err != nil {
			return fmt.Errorf("delete published events: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

func readBatch(ctx context.Context, tx db.Tx) ([]int64, []bus.Message, error) {
	rows, err := tx.Query(ctx, `SELECT id, event_key, payload FROM event_outbox ORDER BY id LIMIT $1`, batchSize)
	if err != nil {
		return nil, nil, fmt.Errorf("read outbox: %w", err)
	}
	defer rows.Close()
	var ids []int64
	var msgs []bus.Message
	for rows.Next() {
		var id int64
		var key string
		var payload []byte
		if err := rows.Scan(&id, &key, &payload); err != nil {
			return nil, nil, fmt.Errorf("scan outbox event: %w", err)
		}
		ids = append(ids, id)
		msgs = append(msgs, bus.Message{Key: []byte(key), Value: payload})
	}
	return ids, msgs, rows.Err()
}
