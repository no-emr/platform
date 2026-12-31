package processor

import (
	"regexp"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/clinical"
)

func loadLibrary(t *testing.T) (*PromptLibrary, *clinical.Ontology) {
	t.Helper()
	o, err := clinical.LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatalf("LoadOntology() error = %v", err)
	}
	lib, err := LoadPromptLibrary("../../prompts", o)
	if err != nil {
		t.Fatalf("LoadPromptLibrary() error = %v", err)
	}
	return lib, o
}

func TestPromptLibrary_BudgetAndAxes(t *testing.T) {
	lib, _ := loadLibrary(t)
	for sourceType := range promptFiles {
		p := lib.Get(sourceType)
		if p.Text == "" || len(p.Version) != 12 {
			t.Errorf("%s: empty prompt or version", sourceType)
		}
		if len(p.Text) > promptBudget {
			t.Errorf("%s prompt is %d bytes, budget %d", sourceType, len(p.Text), promptBudget)
		}
		if !strings.Contains(p.Text, `"source_type" to "`+sourceType+`"`) {
			t.Errorf("%s: missing source_type instruction", sourceType)
		}
		t.Logf("%s: %d bytes, version %s", sourceType, len(p.Text), p.Version)
	}

	rx := lib.Get(clinical.SourcePrescriptionImage).Text
	if strings.Contains(rx, "PROC_") || strings.Contains(rx, "EVENT_ER_VISIT") {
		t.Error("prescription prompt should not include PROC/EVENT axes")
	}
	if !strings.Contains(rx, "MEDCLASS_BIGUANIDE") || !strings.Contains(rx, "# EXTRACTION EXAMPLES") {
		t.Error("prescription prompt missing medication classes or examples")
	}
}

// A prompt must offer every tag its own rules and examples use, and have room
// for at least one example
func TestPromptLibrary_OffersTheTagsItUses(t *testing.T) {
	lib, o := loadLibrary(t)
	tagPattern := regexp.MustCompile(`\b[A-Z]+_[A-Z0-9_]+\b`)
	for sourceType := range promptFiles {
		text := lib.Get(sourceType).Text
		if !strings.Contains(text, "# EXTRACTION EXAMPLES") {
			t.Errorf("%s: no example fits", sourceType)
		}
		offered := map[string]bool{}
		for _, axis := range sourceAxes[sourceType] {
			for _, tag := range o.TagsByAxis(axis) {
				offered[tag.ID] = true
			}
		}
		for _, id := range tagPattern.FindAllString(text, -1) {
			if o.Has(id) && !offered[id] {
				t.Errorf("%s: uses %s but does not offer it", sourceType, id)
				offered[id] = true
			}
		}
	}
}

func TestPromptLibrary_UnknownFallsBackToPrescription(t *testing.T) {
	lib, _ := loadLibrary(t)
	if lib.Get("unknown").SourceType != clinical.SourcePrescriptionImage {
		t.Error("unknown source type should fall back to prescription prompt")
	}
}

func TestFitExamples(t *testing.T) {
	ex := "# Title\n\n## Example 1\naaaa\n\n## Example 2\nbbbbbbbbbbbbbbbbbbbb\n"
	if got := fitExamples(ex, 1000); !strings.Contains(got, "Example 2") {
		t.Errorf("fitExamples() with room = %q", got)
	}
	if got := fitExamples(ex, 25); !strings.Contains(got, "Example 1") || strings.Contains(got, "Example 2") {
		t.Errorf("fitExamples() tight budget = %q", got)
	}
	if fitExamples(ex, 0) != "" {
		t.Error("fitExamples() with no budget should be empty")
	}
}
