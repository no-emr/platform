package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	processorpkg "github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/internal/worker"
	"github.com/no-emr/platform/pkg/bus"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/wake"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// Initialize logger
	environment := "production"
	if cfg.IsDevelopment() {
		environment = "development"
	}

	if err := logger.Initialize(environment); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	logger.Info("starting processor service",
		zap.String("environment", cfg.Environment),
	)
	if err := cfg.ValidateWorker(); err != nil {
		logger.Fatal("invalid worker settings", zap.Error(err))
	}
	waker, err := wake.New(context.Background(), cfg.Wake)
	if err != nil {
		logger.Fatal("failed to initialize waking", zap.Error(err))
	}

	// Message bus (BUS_PROVIDER)
	consumer, err := busprovider.NewSubscriber(context.Background(), cfg, bus.TopicProcessing, bus.ConsumerProcessor, 3)
	if err != nil {
		logger.Fatal("failed to initialize bus subscriber", zap.Error(err))
	}
	producer, err := busprovider.NewPublisher(context.Background(), cfg)
	if err != nil {
		logger.Fatal("failed to initialize bus publisher", zap.Error(err))
	}
	defer producer.Close()
	// Events the processor publishes wake the dispatcher (drain mode)
	producer = wake.Publisher(producer, waker)
	logger.Info("message bus initialized", zap.String("bus", busprovider.Describe(cfg)), zap.String("topic", bus.TopicProcessing))

	// Database, vault, storage, ontology, prompts and AI provider
	p, err := processorpkg.NewService(context.Background(), cfg, producer)
	if err != nil {
		logger.Fatal("failed to initialize processor", zap.Error(err))
	}
	defer p.Close()

	if cfg.Worker.Mode == "drain" {
		drainer, ok := consumer.(bus.Drainer)
		if !ok {
			logger.Fatal("drain mode needs BUS_PROVIDER=postgres")
		}
		h := worker.Handler(func(ctx context.Context) (map[string]int, error) {
			n, err := drainer.Drain(ctx, p.HandleMessage)
			if n > 0 {
				// Processing records events in the outbox
				waker.Wake(ctx, wake.Dispatcher)
			}
			return map[string]int{"documents": n}, err
		}, cfg.Worker.DrainBudget, false)
		if err := worker.Serve(cfg.Worker.Port, h, 30*time.Second); err != nil {
			logger.Fatal("processor stopped", zap.Error(err))
		}
		logger.Info("processor stopped")
		return
	}

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start consumer with error group
	g, gCtx := errgroup.WithContext(ctx)

	// Start processing consumer
	g.Go(func() error {
		logger.Info("starting processing consumer")
		return consumer.Start(gCtx, p.HandleMessage)
	})

	logger.Info("processor service started")

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-quit:
		logger.Info("received shutdown signal", zap.String("signal", sig.String()))
	case <-gCtx.Done():
		logger.Info("context cancelled")
	}

	// Cancel context to stop consumer
	cancel()

	// Wait for consumer to finish with timeout
	shutdownTimeout := 10 * time.Second
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- g.Wait()
	}()

	select {
	case err := <-shutdownDone:
		if err != nil && err != context.Canceled {
			logger.Error("error during shutdown", zap.Error(err))
		} else {
			logger.Info("graceful shutdown complete")
		}
	case <-shutdownCtx.Done():
		logger.Warn("shutdown timeout exceeded - forcing exit")
	}

	// Close consumer
	if err := consumer.Close(); err != nil {
		logger.Error("failed to close consumer", zap.Error(err))
	}

	logger.Info("processor service stopped")
}
