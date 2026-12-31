package processor

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/no-emr/platform/internal/clinical"
)

// promptBudget is the target maximum size of an extraction system instruction
const promptBudget = 64 * 1024

// promptFiles maps a source type to its prompt file stem in prompts/extraction
var promptFiles = map[string]string{
	clinical.SourcePrescriptionImage: "prescription",
	clinical.SourceClinicalNote:      "clinical_note",
	clinical.SourceLabPDF:            "lab_report",
	clinical.SourceVoiceNote:         "voice_note",
	clinical.SourceUserText:          "user_text",
}

// commonAxes apply to facts of every type
var commonAxes = []string{"FACT", "ORGAN", "ASSERT", "TEMP", "SEV", "DEMO", "ALLERGEN"}

// sourceAxes lists the ontology axes injected for each source type: the axes
// of every fact type such a document commonly carries. A tag that is not
// offered is rarely chosen, and a search by that tag then misses the fact.
var sourceAxes = map[string][]string{
	// Prescriptions also state why (diagnosis, complaint), vitals and tests
	clinical.SourcePrescriptionImage: withCommonAxes("MEDCLASS", "COND", "SYMPTOM", "LAB", "VITAL"),
	// Lab reports also state the clinical indication and drugs affecting the result
	clinical.SourceLabPDF:       withCommonAxes("LAB", "VITAL", "COND", "MEDCLASS"),
	clinical.SourceVoiceNote:    narrativeAxes,
	clinical.SourceUserText:     narrativeAxes,
	clinical.SourceClinicalNote: narrativeAxes,
}

// taggingAxes are the axes offered when tagging facts read by code: type and
// polarity come from the record, never from the model
var taggingAxes = []string{"ORGAN", "TEMP", "SEV", "DEMO", "ALLERGEN", "MEDCLASS", "COND", "SYMPTOM", "PROC", "EVENT", "LAB", "VITAL", "SOCIAL"}

// narrativeAxes is every axis: free text can carry any fact
var narrativeAxes = withCommonAxes("MEDCLASS", "COND", "SYMPTOM", "PROC", "EVENT", "LAB", "VITAL", "SOCIAL")

func withCommonAxes(axes ...string) []string {
	return append(append([]string{}, commonAxes...), axes...)
}

// smallAxes are rendered with display names; other axes as compact ID lists
var smallAxes = map[string]bool{"FACT": true, "ORGAN": true, "ASSERT": true, "TEMP": true, "SEV": true, "SOCIAL": true, "DEMO": true}

// Prompt is an assembled extraction system instruction
type Prompt struct {
	SourceType string
	Text       string
	// Version identifies the prompt content (full text and ontology version)
	Version string
}

// PromptLibrary assembles extraction prompts by source type. Prompts are
// built once at startup.
type PromptLibrary struct {
	prompts map[string]Prompt
	tagging Prompt
}

// LoadPromptLibrary reads prompts/extraction/*.md under dir and assembles one
// prompt per source type
func LoadPromptLibrary(dir string, o *clinical.Ontology) (*PromptLibrary, error) {
	extractionDir := filepath.Join(dir, "extraction")
	base, err := os.ReadFile(filepath.Join(extractionDir, "base.md"))
	if err != nil {
		return nil, fmt.Errorf("read base prompt: %w", err)
	}

	lib := &PromptLibrary{prompts: make(map[string]Prompt, len(promptFiles))}
	for sourceType, stem := range promptFiles {
		typePrompt, err := os.ReadFile(filepath.Join(extractionDir, stem+".md"))
		if err != nil {
			return nil, fmt.Errorf("read %s prompt: %w", stem, err)
		}
		examples, err := os.ReadFile(filepath.Join(extractionDir, stem+".examples.md"))
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("read %s examples: %w", stem, err)
		}
		lib.prompts[sourceType] = assemblePrompt(sourceType, string(base), string(typePrompt), string(examples), o)
	}
	tagging, err := os.ReadFile(filepath.Join(dir, "tagging", "structured.md"))
	if err != nil {
		return nil, fmt.Errorf("read tagging prompt: %w", err)
	}
	lib.tagging = assembleTagging(string(tagging), o)
	return lib, nil
}

// Tagging is the instruction for adding tags to facts code has read from a structured record
func (l *PromptLibrary) Tagging() Prompt { return l.tagging }

func assembleTagging(instructions string, o *clinical.Ontology) Prompt {
	text := strings.TrimSpace(instructions) + "\n\n" + renderVocabulary(o, taggingAxes)
	h := sha256.New()
	h.Write([]byte(text))
	h.Write([]byte(o.Version))
	h.Write([]byte(o.SourceSHA256))
	return Prompt{SourceType: "tagging", Text: text, Version: hex.EncodeToString(h.Sum(nil))[:12]}
}

// Get returns the prompt for a source type, falling back to the prescription prompt
func (l *PromptLibrary) Get(sourceType string) Prompt {
	if p, ok := l.prompts[sourceType]; ok {
		return p
	}
	return l.prompts[clinical.SourcePrescriptionImage]
}

func assemblePrompt(sourceType, base, typePrompt, examples string, o *clinical.Ontology) Prompt {
	vocabulary := renderVocabulary(o, sourceAxes[sourceType])
	instructions := fmt.Sprintf(`
---

# OUTPUT INSTRUCTIONS

- Return ONLY one JSON object following the extraction schema above. No prose, no markdown fences.
- Set "source_type" to "%s".
- Use only tags from the CANONICAL TAG VOCABULARY. If no tag fits, leave it out; never invent tags.
- Give every fact a unique "id" and link related facts with "links" using only FACT LINK TYPES.
- Give every fact an "assertion" (present, absent, possible, unknown); medications, conditions and allergies also a "status". "Denies X" / "no X" is assertion absent.
- Put dates you can read into data fields (start_date, collection_date, onset_date, date_administered) and the document's date into "document_date", as YYYY-MM-DD.
- Copy values and units exactly as written; never convert units.
- Copy text_chunks verbatim from the source. Put any summary of your own in extraction_notes.
`, sourceType)

	parts := []string{strings.TrimSpace(base), strings.TrimSpace(typePrompt), vocabulary, renderLinkTypes(o)}
	used := 0
	for _, p := range parts {
		used += len(p)
	}
	used += len(instructions)

	included := fitExamples(examples, promptBudget-used)
	if included != "" {
		parts = append(parts, "# EXTRACTION EXAMPLES\n\n"+included)
	}
	parts = append(parts, strings.TrimSpace(instructions))
	text := strings.Join(parts, "\n\n")

	// The whole text, so any change to rules, tags, links or examples shows.
	// The ontology version adds definitions the text does not print.
	h := sha256.New()
	h.Write([]byte(text))
	h.Write([]byte(o.Version))
	h.Write([]byte(o.SourceSHA256))
	return Prompt{SourceType: sourceType, Text: text, Version: hex.EncodeToString(h.Sum(nil))[:12]}
}

// fitExamples returns the leading whole examples ("## Example" sections) that fit in budget bytes
func fitExamples(examples string, budget int) string {
	if budget <= 0 || strings.TrimSpace(examples) == "" {
		return ""
	}
	sections := strings.Split(examples, "\n## Example")
	var b strings.Builder
	for i, sec := range sections {
		if i == 0 {
			continue // file title
		}
		chunk := "## Example" + sec
		if b.Len()+len(chunk) > budget {
			break
		}
		b.WriteString(strings.TrimSpace(chunk))
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// renderLinkTypes lists the allowed fact link types with their endpoint fact types
func renderLinkTypes(o *clinical.Ontology) string {
	var b strings.Builder
	b.WriteString("# FACT LINK TYPES\n\nA link on fact X reads \"X <link type> target\". (FROM -> TO) are the allowed fact types of X and the target, without the FACT_ prefix; * = any.\n\n")
	short := func(types []string) string {
		out := make([]string, len(types))
		for i, t := range types {
			out[i] = strings.TrimPrefix(t, "FACT_")
		}
		return strings.Join(out, "|")
	}
	for _, l := range o.LinkTypes {
		fmt.Fprintf(&b, "- %s (%s -> %s): %s\n", l.Type, short(l.From), short(l.To), l.Description)
	}
	return strings.TrimSpace(b.String())
}

// renderVocabulary lists the allowed tags for the given axes
func renderVocabulary(o *clinical.Ontology, axes []string) string {
	var b strings.Builder
	b.WriteString("# CANONICAL TAG VOCABULARY\n\nOnly these tags are valid. Child tags imply their parents; tag the most specific class and its listed parents.\n")
	for _, axis := range axes {
		tags := o.TagsByAxis(axis)
		if len(tags) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n", axis)
		if smallAxes[axis] {
			for _, t := range tags {
				fmt.Fprintf(&b, "- %s: %s\n", t.ID, t.DisplayName)
			}
			continue
		}
		byCategory := map[string][]string{}
		var categories []string
		for _, t := range tags {
			if _, seen := byCategory[t.Category]; !seen {
				categories = append(categories, t.Category)
			}
			byCategory[t.Category] = append(byCategory[t.Category], t.ID)
		}
		sort.Strings(categories)
		for _, c := range categories {
			label := c
			if label == "" {
				label = "General"
			}
			fmt.Fprintf(&b, "- %s: %s\n", label, strings.Join(byCategory[c], ", "))
		}
	}
	return strings.TrimSpace(b.String())
}
