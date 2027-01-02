// Package dispatch runs the dispatcher's work once, for drain mode
// (NOEMR_WORKER_MODE=drain): what its loops do continuously, done in passes
// until nothing is ready.
package dispatch

import (
	"context"

	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/internal/webhook"
	"github.com/no-emr/platform/pkg/bus"
)

// Parts are the dispatcher's workers
type Parts struct {
	Relay     *outbox.Relay
	Events    bus.Drainer // the dispatcher's subscription to the events topic
	Handle    bus.Handler // turns an event into webhook deliveries
	Deliverer *webhook.Deliverer
	// Eraser erases records whose deletion window ended; nil skips it
	Eraser *erase.Service
}

// maxPasses bounds one drain; the next drain picks up the rest
const maxPasses = 10

// Drain relays the outbox, turns events into webhook deliveries, sends those
// due, and erases records whose deletion window ended (which records more
// events), in passes until one finds nothing. Retries due later wait for
// the next drain.
func Drain(ctx context.Context, p Parts) (map[string]int, error) {
	total := map[string]int{"events_relayed": 0, "events_handled": 0, "webhooks_attempted": 0, "records_erased": 0}
	for pass := 0; pass < maxPasses && ctx.Err() == nil; pass++ {
		relayed, err := p.Relay.Drain(ctx)
		total["events_relayed"] += relayed
		if err != nil {
			return total, err
		}
		handled, err := p.Events.Drain(ctx, p.Handle)
		total["events_handled"] += handled
		if err != nil {
			return total, err
		}
		sent, err := p.Deliverer.Drain(ctx)
		total["webhooks_attempted"] += sent
		if err != nil {
			return total, err
		}
		erased := 0
		if pass == 0 && p.Eraser != nil {
			erased, err = p.Eraser.Sweep(ctx)
			total["records_erased"] += erased
			if err != nil {
				return total, err
			}
		}
		if relayed+handled+sent+erased == 0 {
			break
		}
	}
	return total, nil
}
