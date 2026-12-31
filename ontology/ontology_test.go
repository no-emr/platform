// Package ontology holds the canonical tag set. canonical-tags.md is the only
// tag definition; tags.json is generated from it by `go run ./cmd/ontology gen`.
package ontology

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/clinical"
)

// tagRef matches tag IDs with a known axis prefix; wildcards like MEDCLASS_* are excluded
var tagRef = regexp.MustCompile(`\b(?:FACT|ORGAN|ASSERT|TEMP|SEV|MEDCLASS|COND|SYMPTOM|PROC|EVENT|LAB|VITAL|SOCIAL|DEMO|ALLERGEN)_[A-Z0-9]+(?:_[A-Z0-9]+)*\b(?:[^*A-Za-z0-9_]|$)`)

func loadOntology(t *testing.T) *clinical.Ontology {
	t.Helper()
	o, err := clinical.LoadOntology("tags.json")
	if err != nil {
		t.Fatalf("LoadOntology() error = %v", err)
	}
	return o
}

func TestTagsJSONIsUpToDate(t *testing.T) {
	md, err := os.ReadFile("canonical-tags.md")
	if err != nil {
		t.Fatal(err)
	}
	generated, err := clinical.GenerateOntologyJSON(md)
	if err != nil {
		t.Fatalf("GenerateOntologyJSON() error = %v", err)
	}
	current, err := os.ReadFile("tags.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(generated, current) {
		t.Fatal("ontology/tags.json is stale; run: go run ./cmd/ontology gen")
	}
}

// TestReferencedTagsExist checks that every tag used in prompts and examples
// exists in the ontology. Fix the ontology or the file; do not
// special-case tags here.
func TestReferencedTagsExist(t *testing.T) {
	o := loadOntology(t)

	var files []string
	for _, pattern := range []string{
		"../prompts/extraction/*.md",
		"../prompts/tagging/*.md",
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	if len(files) == 0 {
		t.Fatal("no prompt or example files found")
	}

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		missing := map[string]bool{}
		for _, m := range tagRef.FindAllString(string(data), -1) {
			tag := strings.TrimRight(m, " \t\r\n\"',.;:)]}|`/>")
			tag = regexp.MustCompile(`[^A-Z0-9_]+$`).ReplaceAllString(tag, "")
			if !o.Has(tag) {
				missing[tag] = true
			}
		}
		if len(missing) > 0 {
			var tags []string
			for tag := range missing {
				tags = append(tags, tag)
			}
			sort.Strings(tags)
			t.Errorf("%s uses %d unknown tags: %s", path, len(tags), strings.Join(tags, ", "))
		}
	}
}

// tagsArray matches JSON "tags": [...] arrays in example extractions
var tagsArray = regexp.MustCompile(`"tags"\s*:\s*\[([^\]]*)\]`)
var quoted = regexp.MustCompile(`"([^"]+)"`)

// TestExampleTagArraysValid checks every entry of every "tags" array in the
// example files, whatever its prefix.
func TestExampleTagArraysValid(t *testing.T) {
	o := loadOntology(t)
	files, err := filepath.Glob("../prompts/extraction/*.examples.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		missing := map[string]bool{}
		for _, arr := range tagsArray.FindAllStringSubmatch(string(data), -1) {
			for _, q := range quoted.FindAllStringSubmatch(arr[1], -1) {
				if !o.Has(q[1]) {
					missing[q[1]] = true
				}
			}
		}
		if len(missing) > 0 {
			var tags []string
			for tag := range missing {
				tags = append(tags, tag)
			}
			sort.Strings(tags)
			t.Errorf("%s has %d unknown tags in tags arrays: %s", path, len(tags), strings.Join(tags, ", "))
		}
	}
}

func TestEveryFactTypeExists(t *testing.T) {
	o := loadOntology(t)
	for _, ft := range []string{
		"FACT_MEDICATION", "FACT_CONDITION", "FACT_SYMPTOM", "FACT_PROCEDURE", "FACT_LAB",
		"FACT_VITAL", "FACT_OBSERVATION", "FACT_IMAGING_REPORT", "FACT_ALLERGY", "FACT_IMMUNIZATION",
		"FACT_ENCOUNTER", "FACT_INSTRUCTION", "FACT_DEVICE", "FACT_SOCIAL_HISTORY",
		"FACT_FAMILY_HISTORY", "FACT_FUNCTIONAL_STATUS",
	} {
		if !o.IsFactType(ft) {
			t.Errorf("fact type %s missing from ontology", ft)
		}
	}
}

// TestNoClinicalRules keeps interaction and contraindication rules out of the
// ontology: clinical rules belong to apps (docs/design.md, section 11)
func TestNoClinicalRules(t *testing.T) {
	md, err := os.ReadFile("canonical-tags.md")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`(?m)^\(\s*[A-Z0-9_]+\s*,\s*[A-Z0-9_]+\s*,\s*'[a-z_]+'\s*\)`)
	if m := rule.FindAll(md, 3); len(m) > 0 {
		t.Errorf("canonical-tags.md has tag-pair rules, e.g. %s", bytes.Join(m, []byte("; ")))
	}
}
