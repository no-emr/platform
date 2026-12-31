package processor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/fhir"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

// structuredModel names the code that read a structured record, in each fact's provenance
const structuredModel = "code:fhir-r4"

// taggingMaxTokens bounds the tag answer: a few tags per fact
const taggingMaxTokens = 8192

// readStructured maps a FHIR bundle in code, then asks the model for tags
// only. The model never sets a fact's type, wording, polarity, status, date,
// dose or value. ok is false when the run failed and was recorded.
//
// A tagging failure fails the run rather than storing untagged facts: the
// high-alert medication check reads drug-class tags, and an untagged
// anticoagulant without a dose would not be flagged.
func (d *DocumentProcessor) readStructured(ctx context.Context, job *models.DocumentJob, data []byte, prompt Prompt, log *ingest.ExtractionLog) (*clinical.Extraction, *ai.GenerateResponse, bool) {
	mapped, err := fhir.Map(data)
	if err != nil {
		log.ErrorMessage = "structured record: " + err.Error()
		d.recordFailure(ctx, *log)
		return nil, nil, false
	}
	ex := mapped.Extraction
	if len(ex.Facts) == 0 {
		// Nothing to tag: no model call
		return ex, &ai.GenerateResponse{Model: "none"}, true
	}

	type item struct {
		ID       string `json:"id"`
		FactType string `json:"fact_type"`
		RawName  string `json:"raw_name"`
	}
	items := make([]item, len(ex.Facts))
	for i, f := range ex.Facts {
		items[i] = item{ID: f.ID, FactType: f.FactType, RawName: f.RawName}
	}
	input, err := json.Marshal(items)
	if err != nil {
		log.ErrorMessage = "encode facts for tagging: " + err.Error()
		d.recordFailure(ctx, *log)
		return nil, nil, false
	}
	resp, err := d.provider.Generate(ctx, &ai.GenerateRequest{
		TenantID:     job.TenantID,
		MessageText:  "Add tags to these facts:\n" + string(input),
		SystemPrompt: prompt.Text,
		MaxTokens:    taggingMaxTokens,
		JSONOutput:   true,
	})
	if err != nil {
		log.ErrorMessage = "tagging model call failed: " + err.Error()
		d.recordFailure(ctx, *log)
		logger.WarnCtx(ctx, "tagging model call failed", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID), zap.Error(err))
		return nil, nil, false
	}
	log.ExtractionModel = resp.Model
	log.TokensInput = resp.InputTokens
	log.TokensOutput = resp.OutputTokens
	log.RawOutput = []byte(resp.Text)

	tags, err := parseTags(resp.Text)
	if err != nil {
		log.ErrorMessage = err.Error()
		if resp.Truncated {
			log.ErrorMessage = fmt.Sprintf("tag answer cut off at %d tokens: %v", taggingMaxTokens, err)
		}
		d.recordFailure(ctx, *log)
		return nil, nil, false
	}
	for i := range ex.Facts {
		ex.Facts[i].Tags = append(ex.Facts[i].Tags, allowedTags(tags[ex.Facts[i].ID])...)
	}
	return ex, resp, true
}

// parseTags reads {"tags": {"<id>": ["TAG", ...]}} from the model's answer
func parseTags(text string) (map[string][]string, error) {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return nil, fmt.Errorf("tagging: no JSON object in model output")
	}
	var out struct {
		Tags map[string][]string `json:"tags"`
	}
	if err := json.NewDecoder(bytes.NewReader([]byte(text[start:]))).Decode(&out); err != nil {
		return nil, fmt.Errorf("tagging: decode JSON: %w", err)
	}
	if out.Tags == nil {
		return nil, fmt.Errorf("tagging: no tags object in model output")
	}
	return out.Tags, nil
}

// allowedTags drops type and polarity tags: code sets those from the record.
// Tags outside the ontology pass on, so Prepare drops and records them.
func allowedTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || strings.HasPrefix(t, "FACT_") || strings.HasPrefix(t, "ASSERT_") {
			continue
		}
		out = append(out, t)
	}
	return out
}
