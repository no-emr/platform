// Command dispatcher publishes the events of fact writes on the events topic
// (internal/outbox) and delivers events to webhooks (internal/webhook). Any
// number of instances can run.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/no-emr/platform/internal/dispatch"
	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/internal/webhook"
	"github.com/no-emr/platform/internal/worker"
	"github.com/no-emr/platform/pkg/bus"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// consumerWorkers handle events concurrently; each only writes a few rows
const consumerWorkers = 4

func main() {
	if os.Getenv("SERVICE_NAME") == "" {
		os.Setenv("SERVICE_NAME", "dispatcher")
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}
	environment := "production"
	if cfg.IsDevelopment() {
		environment = "development"
	}
	if err := logger.Initialize(environment); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	database, err := db.NewPostgres(cfg.Database)
	if err != nil {
		logger.Fatal("failed to connect to database", zap.Error(err))
	}
	defer database.Close()
	keys, err := vault.FromConfig(cfg.Vault, database)
	if err != nil {
		logger.Fatal("failed to initialize vault", zap.Error(err))
	}
	defer keys.Close()
	publisher, err := busprovider.NewPublisher(context.Background(), cfg)
	if err != nil {
		logger.Fatal("failed to initialize bus publisher", zap.Error(err))
	}
	defer publisher.Close()
	subscriber, err := busprovider.NewSubscriber(context.Background(), cfg, bus.TopicEvents, bus.ConsumerDispatcher, consumerWorkers)
	if err != nil {
		logger.Fatal("failed to initialize bus subscriber", zap.Error(err))
	}
	defer subscriber.Close()

	if cfg.Webhook.AllowPrivate {
		logger.Warn("WEBHOOK_ALLOW_PRIVATE is set: webhooks may reach private addresses over http")
	}
	webhooks := webhook.NewStore(database, keys, cfg.Webhook.AllowPrivate)

	// Erasing records whose deletion window ended, and expired exports
	store, err := storage.New(context.Background(), cfg.Storage)
	if err != nil {
		logger.Fatal("failed to initialize storage", zap.Error(err))
	}
	defer store.Close()
	artifacts := vault.NewArtifactStore(store, keys)
	records := tenant.NewService(tenant.NewStore(database)).WithKeys(keys).WithArtifacts(artifacts)
	eraser := erase.New(database, artifacts, records, cfg.API.DeletionWindow).WithPublisher(publisher)

	relay := outbox.NewRelay(database, publisher, bus.TopicEvents)
	deliverer := webhook.NewDeliverer(webhooks, cfg.Webhook)

	if err := cfg.ValidateWorker(); err != nil {
		logger.Fatal("invalid worker settings", zap.Error(err))
	}
	if cfg.Worker.Mode == "drain" {
		drainer, ok := subscriber.(bus.Drainer)
		if !ok {
			logger.Fatal("drain mode needs BUS_PROVIDER=postgres")
		}
		h := worker.Handler(func(ctx context.Context) (map[string]int, error) {
			return dispatch.Drain(ctx, dispatch.Parts{Relay: relay, Events: drainer, Handle: webhooks.HandleEvent,
				Deliverer: deliverer, Eraser: eraser})
		}, cfg.Worker.DrainBudget, true)
		if err := worker.Serve(cfg.Worker.Port, h, 30*time.Second); err != nil {
			logger.Fatal("dispatcher stopped", zap.Error(err))
		}
		logger.Info("dispatcher stopped")
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return relay.Run(ctx) })
	g.Go(func() error { return subscriber.Start(ctx, webhooks.HandleEvent) })
	g.Go(func() error { return deliverer.Run(ctx) })
	g.Go(func() error { return eraser.Run(ctx, time.Minute) })
	logger.Info("dispatcher started", zap.String("bus", busprovider.Describe(cfg)))

	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("dispatcher failed", zap.Error(err))
		_ = logger.Sync()
		os.Exit(1)
	}
	logger.Info("dispatcher stopped")
}
