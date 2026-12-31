// Package webhook delivers an organization's events (pkg/events) to HTTPS
// endpoints registered by the platform operator. cmd/dispatcher runs it: the
// Enqueuer turns each event on the bus into one stored delivery per matching
// webhook, and the Deliverer sends deliveries with retries.
package webhook

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/vault"
)

// ErrNotFound is returned when the tenant or webhook does not exist
var ErrNotFound = errors.New("webhook: not found")

// ValidationError is a client error in a webhook registration
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// maxPerTenant bounds the deliveries one event can cause
const maxPerTenant = 10

// secretPrefix marks signing secrets so they are recognisable in secret scanners
const secretPrefix = "whsec_"

// Sealer encrypts signing secrets and pending payloads (implemented by vault.Vault)
type Sealer interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error)
}

// Webhook is a registered endpoint with its delivery state
type Webhook struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
	// EventTypes are the events sent; empty means every type
	EventTypes []string  `json:"event_types"`
	CreatedAt  time.Time `json:"created_at"`
	// Pending and Failed count deliveries waiting to be sent and given up on (last 30 days)
	Pending         int        `json:"pending"`
	Failed          int        `json:"failed"`
	LastDeliveredAt *time.Time `json:"last_delivered_at,omitempty"`
	// LastError is the class of the newest undelivered event's last failure (http_500, timeout, ...)
	LastError string `json:"last_error,omitempty"`
}

// Store reads and writes webhooks and their deliveries
type Store struct {
	db     db.DB
	sealer Sealer
	// allowPrivate accepts http:// and private addresses (local development)
	allowPrivate bool
}

// NewStore creates a webhook store
func NewStore(database db.DB, sealer Sealer, allowPrivate bool) *Store {
	return &Store{db: database, sealer: sealer, allowPrivate: allowPrivate}
}

// Create registers an endpoint and returns its signing secret in plaintext exactly once
func (s *Store) Create(ctx context.Context, tenantID, endpoint, label string, eventTypes []string) (*Webhook, string, error) {
	if err := validateURL(endpoint, s.allowPrivate); err != nil {
		return nil, "", err
	}
	if len(label) > 200 {
		return nil, "", &ValidationError{"label exceeds 200 characters"}
	}
	types := []string{}
	for _, t := range eventTypes {
		if !slices.Contains(events.Types, t) {
			return nil, "", &ValidationError{fmt.Sprintf("unknown event type %q (valid: %s)", t, strings.Join(events.Types, ", "))}
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return nil, "", fmt.Errorf("generate webhook secret: %w", err)
	}
	secret := secretPrefix + base64.RawURLEncoding.EncodeToString(random)
	w := &Webhook{ID: uuid.NewString(), URL: endpoint, Label: label, EventTypes: types}
	sealed, err := s.sealer.Seal(ctx, tenantID, vault.PurposeWebhookSecret, w.ID, []byte(secret))
	if errors.Is(err, vault.ErrNoTenant) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("encrypt webhook secret: %w", err)
	}
	err = s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM webhook WHERE tenant_id = $1`, tenantID).Scan(&n); err != nil {
			return fmt.Errorf("count webhooks: %w", err)
		}
		if n >= maxPerTenant {
			return &ValidationError{fmt.Sprintf("an organization can have at most %d webhooks", maxPerTenant)}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO webhook (id, tenant_id, url, label, event_types, secret_enc)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
			w.ID, tenantID, w.URL, w.Label, w.EventTypes, sealed).Scan(&w.CreatedAt)
	})
	if err != nil {
		return nil, "", fmt.Errorf("create webhook: %w", err)
	}
	return w, secret, nil
}

// List returns a tenant's webhooks with their delivery state, without secrets
func (s *Store) List(ctx context.Context, tenantID string) ([]Webhook, error) {
	out := []Webhook{}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT w.id::text, w.url, w.label, w.event_types, w.created_at,
			       COUNT(d.id) FILTER (WHERE d.status = 'pending'), COUNT(d.id) FILTER (WHERE d.status = 'failed'),
			       MAX(d.completed_at) FILTER (WHERE d.status = 'delivered'),
			       COALESCE((ARRAY_AGG(d.last_error ORDER BY d.created_at DESC)
			                 FILTER (WHERE d.status <> 'delivered' AND d.last_error IS NOT NULL))[1], '')
			FROM webhook w LEFT JOIN webhook_delivery d ON d.tenant_id = w.tenant_id AND d.webhook_id = w.id
			WHERE w.tenant_id = $1
			GROUP BY w.id ORDER BY w.created_at`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var w Webhook
			if err := rows.Scan(&w.ID, &w.URL, &w.Label, typeMap.SQLScanner(&w.EventTypes), &w.CreatedAt,
				&w.Pending, &w.Failed, &w.LastDeliveredAt, &w.LastError); err != nil {
				return err
			}
			out = append(out, w)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	return out, nil
}

// Delete removes a webhook and its undelivered events
func (s *Store) Delete(ctx context.Context, tenantID, webhookID string) error {
	return s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		res, err := tx.Exec(ctx, `DELETE FROM webhook WHERE tenant_id = $1 AND id::text = $2`, tenantID, webhookID)
		if err != nil {
			return fmt.Errorf("delete webhook: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// payloadRecord binds an encrypted payload to its webhook and event
func payloadRecord(webhookID, eventID string) string { return webhookID + "/" + eventID }

// Enqueue stores one delivery of an event per matching webhook of its tenant.
// Enqueuing the same event again is a no-op.
func (s *Store) Enqueue(ctx context.Context, event *events.Envelope, payload []byte) (int, error) {
	var ids []string
	err := s.db.WithTenant(ctx, event.TenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text FROM webhook
			WHERE tenant_id = $1 AND (cardinality(event_types) = 0 OR $2 = ANY(event_types))`, event.TenantID, event.Type)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, fmt.Errorf("find webhooks: %w", err)
	}
	stored := 0
	for _, id := range ids {
		sealed, err := s.sealer.Seal(ctx, event.TenantID, vault.PurposeEvent, payloadRecord(id, event.EventID), payload)
		if err != nil {
			return stored, fmt.Errorf("encrypt event payload: %w", err)
		}
		err = s.db.WithTenant(ctx, event.TenantID, func(tx db.Tx) error {
			res, err := tx.Exec(ctx, `
				INSERT INTO webhook_delivery (tenant_id, webhook_id, event_id, event_type, payload_enc)
				VALUES ($1, $2, $3, $4, $5) ON CONFLICT (webhook_id, event_id) DO NOTHING`,
				event.TenantID, id, event.EventID, event.Type, sealed)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			stored += int(n)
			return nil
		})
		if err != nil {
			return stored, fmt.Errorf("store delivery: %w", err)
		}
	}
	return stored, nil
}

// delivery is one claimed attempt
type delivery struct {
	id, tenantID, webhookID string
	eventID, eventType      string
	url                     string
	attempt                 int
	payloadEnc, secretEnc   []byte
}

// claim leases up to limit due deliveries, at most perWebhook in flight for one
// webhook so that a slow endpoint cannot hold every slot. It reads across
// tenants, as the schema owner. Deliveries of suspended tenants wait.
func (s *Store) claim(ctx context.Context, limit, perWebhook int, lease time.Duration) ([]delivery, error) {
	rows, err := s.db.Query(ctx, `
		WITH due AS (
			SELECT d.id, row_number() OVER (PARTITION BY d.webhook_id ORDER BY d.next_attempt_at, d.created_at) +
			       (SELECT COUNT(*) FROM webhook_delivery b
			        WHERE b.tenant_id = d.tenant_id AND b.webhook_id = d.webhook_id AND b.status = 'pending' AND b.lease_until > NOW()) AS slot
			FROM webhook_delivery d JOIN tenants t ON t.id = d.tenant_id AND t.status = 'active'
			WHERE d.status = 'pending' AND d.next_attempt_at <= NOW()
		), picked AS (
			SELECT d.id FROM webhook_delivery d JOIN due ON due.id = d.id
			WHERE due.slot <= $2 AND d.status = 'pending' AND d.next_attempt_at <= NOW()
			ORDER BY d.next_attempt_at LIMIT $1
			FOR UPDATE OF d SKIP LOCKED
		)
		UPDATE webhook_delivery d
		SET attempts = d.attempts + 1, lease_until = NOW() + make_interval(secs => $3), next_attempt_at = NOW() + make_interval(secs => $3)
		FROM picked, webhook w
		WHERE d.id = picked.id AND w.id = d.webhook_id
		RETURNING d.id::text, d.tenant_id::text, d.webhook_id::text, d.event_id, d.event_type, w.url, d.attempts, d.payload_enc, w.secret_enc`,
		limit, perWebhook, lease.Seconds())
	if err != nil {
		return nil, fmt.Errorf("claim deliveries: %w", err)
	}
	defer rows.Close()
	var out []delivery
	for rows.Next() {
		var d delivery
		if err := rows.Scan(&d.id, &d.tenantID, &d.webhookID, &d.eventID, &d.eventType, &d.url, &d.attempt, &d.payloadEnc, &d.secretEnc); err != nil {
			return nil, fmt.Errorf("scan delivery: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// finish records the outcome of an attempt. An empty errorClass means
// delivered; retryIn 0 gives up. The payload is dropped once no attempt
// remains. An attempt whose lease was taken over changes nothing.
func (s *Store) finish(ctx context.Context, d delivery, errorClass string, retryIn time.Duration) error {
	status := "delivered"
	if errorClass != "" {
		status = "failed"
		if retryIn > 0 {
			status = "pending"
		}
	}
	_, err := s.db.Exec(ctx, `
		UPDATE webhook_delivery SET status = $3, last_error = NULLIF($4, ''), lease_until = NULL,
		       next_attempt_at = NOW() + make_interval(secs => $5),
		       payload_enc = CASE WHEN $3 = 'pending' THEN payload_enc END,
		       completed_at = CASE WHEN $3 = 'pending' THEN NULL ELSE NOW() END
		WHERE id::text = $1 AND attempts = $2 AND status = 'pending'`,
		d.id, d.attempt, status, errorClass, retryIn.Seconds())
	if err != nil {
		return fmt.Errorf("record delivery outcome: %w", err)
	}
	return nil
}

// prune deletes the records of finished deliveries
func (s *Store) prune(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, `
		DELETE FROM webhook_delivery
		WHERE (status = 'delivered' AND completed_at < NOW() - INTERVAL '7 days')
		   OR (status = 'failed' AND completed_at < NOW() - INTERVAL '30 days')`); err != nil {
		return fmt.Errorf("prune deliveries: %w", err)
	}
	return nil
}

// validateURL checks an endpoint at registration. Names are checked again, by
// resolved address, on every delivery (see newClient).
func validateURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Hostname() == "" || len(raw) > 2000:
		return &ValidationError{"url must be an absolute https URL of at most 2000 characters"}
	case u.Scheme != "https" && !(allowPrivate && u.Scheme == "http"):
		return &ValidationError{"url must use https"}
	case u.User != nil:
		return &ValidationError{"url must not contain credentials; deliveries are signed"}
	case u.Fragment != "":
		return &ValidationError{"url must not contain a fragment"}
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !allowPrivate && !publicAddr(addr) {
		return &ValidationError{"url must not point to a private or reserved address"}
	}
	return nil
}

var typeMap = pgtype.NewMap()
