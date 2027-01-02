package processor

import (
	"context"
	"errors"
	"fmt"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// Service is the processor with its dependencies, built from configuration
type Service struct {
	*Processor
	closers []func() error
}

// NewService builds the processor: database, vault, storage, ontology,
// prompts and AI provider. Events are published with publisher.
func NewService(ctx context.Context, cfg *config.Config, publisher bus.Publisher) (*Service, error) {
	s := &Service{}
	fail := func(err error) (*Service, error) {
		_ = s.Close()
		return nil, err
	}

	ontology, err := clinical.LoadOntology(cfg.Clinical.OntologyPath)
	if err != nil {
		return fail(fmt.Errorf("load ontology: %w", err))
	}
	prompts, err := LoadPromptLibrary(cfg.Clinical.PromptsDir, ontology)
	if err != nil {
		return fail(fmt.Errorf("load prompts: %w", err))
	}
	provider, err := ai.FromConfig(cfg.AI)
	if err != nil {
		return fail(err)
	}

	database, err := db.NewPostgres(cfg.Database)
	if err != nil {
		return fail(fmt.Errorf("connect database: %w", err))
	}
	s.closers = append(s.closers, database.Close)

	v, err := vault.FromConfig(cfg.Vault, database)
	if err != nil {
		return fail(fmt.Errorf("vault: %w", err))
	}
	s.closers = append(s.closers, v.Close)

	store, err := storage.New(ctx, cfg.Storage)
	if err != nil {
		return fail(fmt.Errorf("storage: %w", err))
	}
	s.closers = append(s.closers, store.Close)

	facts := clinical.NewPostgresFactStore(database, v)
	sources := ingest.NewStore(database).WithSealer(v)
	writer := ingest.NewWriter(database, facts).WithSealer(v)
	extractor := NewDocumentProcessor(provider, ontology, prompts, sources, writer, facts).WithNameCheck(inbox.New(database, v))
	if cfg.AI.TranscribeBaseURL != "" {
		t, err := ai.NewTranscriber(ai.TranscriberConfig{BaseURL: cfg.AI.TranscribeBaseURL, APIKey: cfg.AI.TranscribeAPIKey,
			Model: cfg.AI.TranscribeModel, Prompt: cfg.AI.TranscribePrompt, Timeout: cfg.AI.Timeout})
		if err != nil {
			return fail(err)
		}
		extractor.WithTranscriber(t)
	}
	s.Processor = New(vault.NewArtifactStore(store, v), extractor, sources, publisher, bus.TopicEvents)
	return s, nil
}

// Close releases the service's connections
func (s *Service) Close() error {
	var errs []error
	for i := len(s.closers) - 1; i >= 0; i-- {
		errs = append(errs, s.closers[i]())
	}
	return errors.Join(errs...)
}
