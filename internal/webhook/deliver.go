package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/vault"
)

const (
	pollInterval  = time.Second
	pruneInterval = time.Hour
	// perWebhook bounds concurrent deliveries to one endpoint
	perWebhook = 4
	// recordTimeout bounds writing an outcome, also during shutdown
	recordTimeout = 10 * time.Second
)

// HandleEvent stores the deliveries of one event from the bus
func (s *Store) HandleEvent(ctx context.Context, msg bus.Message) error {
	event, err := events.Decode(msg.Value)
	if err != nil {
		return bus.Permanent(err)
	}
	if event.TenantID == "" || event.EventID == "" {
		return bus.Permanent(fmt.Errorf("event of type %s has no tenant or event ID", event.Type))
	}
	n, err := s.Enqueue(ctx, event, msg.Value)
	if err != nil {
		return err
	}
	if n > 0 {
		logger.InfoCtx(ctx, "event queued for webhooks", zap.String("tenant_id", event.TenantID),
			zap.String("event_id", event.EventID), zap.String("event_type", event.Type), zap.Int("webhooks", n))
	}
	return nil
}

// Deliverer sends stored deliveries
type Deliverer struct {
	store       *Store
	client      *http.Client
	retry       bus.RetryPolicy
	concurrency int
	lease       time.Duration

	pruneMu   sync.Mutex
	lastPrune time.Time
}

// NewDeliverer creates a deliverer
func NewDeliverer(store *Store, cfg config.WebhookConfig) *Deliverer {
	return &Deliverer{
		store: store, client: newClient(cfg.Timeout, cfg.AllowPrivate), concurrency: max(cfg.Concurrency, 1),
		retry: bus.RetryPolicy{MaxDeliveryAttempts: cfg.MaxAttempts, MinBackoff: cfg.RetryMinBackoff, MaxBackoff: cfg.RetryMaxBackoff},
		// Past this the dispatcher that claimed the delivery is presumed dead
		lease: cfg.Timeout + time.Minute,
	}
}

// Run delivers until ctx is cancelled, then waits for attempts in flight
func (d *Deliverer) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, d.concurrency)
	for ctx.Err() == nil {
		d.pruneDue(ctx)
		claimed := 0
		if free := cap(slots) - len(slots); free > 0 {
			batch, err := d.store.claim(ctx, free, perWebhook, d.lease)
			if err != nil && ctx.Err() == nil {
				logger.WarnCtx(ctx, "claiming webhook deliveries failed", zap.Error(err))
			}
			claimed = len(batch)
			for _, item := range batch {
				slots <- struct{}{}
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-slots }()
					// An attempt that started is finished and recorded even during shutdown
					d.attempt(context.WithoutCancel(ctx), item)
				}()
			}
		}
		if claimed > 0 {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(pollInterval):
		}
	}
	return nil
}

// Drain sends the deliveries that are due, until none is due or ctx ends,
// and returns how many it attempted. Retries due later wait for the next
// drain.
func (d *Deliverer) Drain(ctx context.Context) (int, error) {
	d.pruneDue(ctx)
	attempted := 0
	for ctx.Err() == nil {
		batch, err := d.store.claim(ctx, d.concurrency, perWebhook, d.lease)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			return attempted, fmt.Errorf("claim webhook deliveries: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		var wg sync.WaitGroup
		for _, item := range batch {
			wg.Add(1)
			go func() {
				defer wg.Done()
				d.attempt(context.WithoutCancel(ctx), item)
			}()
		}
		wg.Wait()
		attempted += len(batch)
	}
	return attempted, nil
}

// pruneDue removes old delivery records once per pruneInterval
func (d *Deliverer) pruneDue(ctx context.Context) {
	d.pruneMu.Lock()
	due := time.Since(d.lastPrune) > pruneInterval
	if due {
		d.lastPrune = time.Now()
	}
	d.pruneMu.Unlock()
	if due {
		if err := d.store.prune(ctx); err != nil {
			logger.WarnCtx(ctx, "webhook delivery cleanup failed", zap.Error(err))
		}
	}
}

// attempt sends one delivery and records the outcome
func (d *Deliverer) attempt(ctx context.Context, item delivery) {
	start := time.Now()
	errorClass := d.send(ctx, item)
	var retryIn time.Duration
	if errorClass != "" && item.attempt < d.retry.MaxDeliveryAttempts {
		retryIn = jitter(d.retry.Backoff(item.attempt))
	}
	recordCtx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	if err := d.store.finish(recordCtx, item, errorClass, retryIn); err != nil {
		// The lease expires and the delivery is sent again; receivers deduplicate by event ID
		logger.ErrorCtx(ctx, "webhook outcome not recorded", zap.String("webhook_id", item.webhookID), zap.Error(err))
	}
	// The URL and response are not logged: either can carry secrets or patient data
	fields := []zap.Field{zap.String("tenant_id", item.tenantID), zap.String("webhook_id", item.webhookID),
		zap.String("event_id", item.eventID), zap.String("event_type", item.eventType),
		zap.Int("attempt", item.attempt), zap.Duration("duration", time.Since(start))}
	switch {
	case errorClass == "":
		logger.InfoCtx(ctx, "webhook delivered", fields...)
	case retryIn > 0:
		logger.WarnCtx(ctx, "webhook delivery failed; retrying", append(fields, zap.String("error_class", errorClass), zap.Duration("retry_in", retryIn))...)
	default:
		logger.ErrorCtx(ctx, "webhook delivery given up", append(fields, zap.String("error_class", errorClass))...)
	}
}

// jitter spreads retries over ±20% so that an endpoint coming back is not hit all at once
func jitter(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

// send posts a delivery. It returns "" on a 2xx response, otherwise an error
// class; error values are not returned because they contain the URL.
func (d *Deliverer) send(ctx context.Context, item delivery) string {
	secret, err := d.store.sealer.Open(ctx, item.tenantID, vault.PurposeWebhookSecret, item.webhookID, item.secretEnc)
	if err != nil {
		return "key_unavailable"
	}
	body, err := d.store.sealer.Open(ctx, item.tenantID, vault.PurposeEvent, payloadRecord(item.webhookID, item.eventID), item.payloadEnc)
	if err != nil {
		return "key_unavailable"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, item.url, bytes.NewReader(body))
	if err != nil {
		return "invalid_url"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "NoEMR-Webhooks/1")
	req.Header.Set(events.HeaderEventID, item.eventID)
	req.Header.Set(events.HeaderEventType, item.eventType)
	req.Header.Set(events.HeaderSignature, events.Sign(string(secret), time.Now(), body))
	resp, err := d.client.Do(req)
	if err != nil {
		var netErr net.Error
		switch {
		case errors.Is(err, errBlockedAddress):
			return "blocked_address"
		case errors.As(err, &netErr) && netErr.Timeout():
			return "timeout"
		}
		return "connection_failed"
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // lets the connection be reused
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Sprintf("http_%d", resp.StatusCode)
	}
	return ""
}

var errBlockedAddress = errors.New("webhook: address is private or reserved")

// newClient builds the HTTP client for deliveries. It follows no redirects,
// uses no proxy and, unless allowPrivate, refuses to connect to addresses
// inside the deployment's network. The check runs on the resolved address of
// every connection, so a name that later resolves to a private one is refused.
func newClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !publicAddr(ap.Addr()) {
				return errBlockedAddress
			}
			return nil
		}
	}
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSHandshakeTimeout: timeout, ForceAttemptHTTP2: true,
			MaxIdleConns: 100, MaxIdleConnsPerHost: perWebhook, IdleConnTimeout: 90 * time.Second,
		},
	}
}

// reserved are special-purpose ranges netip has no predicate for, including the
// prefixes that embed an IPv4 address (NAT64, 6to4, Teredo)
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

// publicAddr reports whether a is an ordinary internet address
func publicAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
