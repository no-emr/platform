package clinical

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ExistingRef is a fact already in the patient's record, shown to the model as
// a rec_N reference so new facts can link to it
type ExistingRef struct {
	FactID   string
	FactType string
}

// PrepareOptions carries provenance stamped on every stored fact
type PrepareOptions struct {
	// ReceivedAt is used as the clinical time when a fact carries no date
	ReceivedAt      time.Time
	PipelineVersion string
	ExtractionModel string
	// ExistingRefs maps rec_N references to stored facts that links may target
	ExistingRefs map[string]ExistingRef
	// ReviewUnknowns flags medications whose name, or high-alert dose, is
	// stated as unknown (documents; a strict write may say so explicitly)
	ReviewUnknowns bool
}

// PreparedLink is a validated edge in canonical direction. Each endpoint is
// either an index into Outcome.Facts or, when the index is -1, a stored fact ID.
// At least one endpoint is a new fact.
type PreparedLink struct {
	SourceIndex  int
	SourceFactID string
	TargetIndex  int
	TargetFactID string
	Type         string
	Rationale    string
	Confidence   float64
}

// Outcome is the result of validating an extraction against the ontology
type Outcome struct {
	// Facts are ready to insert, in extraction order
	Facts []NewFact
	// Links between facts, ready to insert after the facts
	Links []PreparedLink
	// RejectedFacts counts facts dropped entirely (bad fact_type, confidence, raw_name,
	// or a missing/contradictory assertion)
	RejectedFacts int
	// NeedsReview counts stored facts that failed a safety-critical rule
	NeedsReview int
	// IdentifyingFieldsRemoved counts identifying data fields dropped (prescriber, patient_name, ...)
	IdentifyingFieldsRemoved int
	// Redactions counts facts whose raw_name or data had identifying text replaced
	Redactions int
	// RejectedTags are unknown tags removed from otherwise valid facts (sorted, unique)
	RejectedTags []string
	// LinksExtracted counts links in the model output; RejectedLinks those dropped
	LinksExtracted int
	RejectedLinks  int
	// RejectedLinkTypes are unknown relationship names (sorted, unique)
	RejectedLinkTypes []string
	// Problems describe why facts or links were rejected (no clinical content, safe to log)
	Problems []string
}

// Prepare validates every fact and link in ex against the ontology. Unknown
// tags are dropped from the fact and reported; a fact without a known FACT_*
// type, or without a resolvable assertion, is rejected (a fact is never assumed
// present). Each fact gets its envelope (assertion, subject, status, ts source),
// a normalized quantity for labs and vitals, and safety review reasons.
// Links must name a known link type (or its inverse), point at an accepted fact
// or an existing record ref, and connect allowed fact types.
func Prepare(ex *Extraction, o *Ontology, opts PrepareOptions) Outcome {
	var out Outcome
	rejectedTags := map[string]bool{}
	accepted := make([]int, len(ex.Facts)) // extraction index -> Outcome.Facts index, -1 if rejected
	byID := map[string]int{}               // local id -> Outcome.Facts index

	for i := range ex.Facts {
		accepted[i] = -1
		f := &ex.Facts[i]

		if !o.IsFactType(f.FactType) {
			out.RejectedFacts++
			out.Problems = append(out.Problems, fmt.Sprintf("fact %d: unknown fact_type", i))
			for _, t := range f.Tags {
				if !o.Has(t) {
					rejectedTags[t] = true
				}
			}
			continue
		}
		if f.RawName == "" {
			out.RejectedFacts++
			out.Problems = append(out.Problems, fmt.Sprintf("fact %d: empty raw_name", i))
			continue
		}
		// Identifiers never enter the clinical store
		data, removed, redactedData := minimize(f.Data)
		rawName, redactedRaw := redactText(f.RawName)
		if len(removed) > 0 {
			out.IdentifyingFieldsRemoved += len(removed)
			out.Problems = append(out.Problems, fmt.Sprintf("fact %d: identifying data fields not stored: %s", i, strings.Join(removed, ", ")))
		}
		if redactedData || redactedRaw {
			out.Redactions++
			out.Problems = append(out.Problems, fmt.Sprintf("fact %d: identifying text (name, contact or ID number) redacted", i))
		}
		if math.IsNaN(f.Confidence) || f.Confidence < 0 || f.Confidence > 1 {
			out.RejectedFacts++
			out.Problems = append(out.Problems, fmt.Sprintf("fact %d: confidence out of range", i))
			continue
		}

		valid, rejected := o.Validate(f)
		for _, t := range rejected {
			rejectedTags[t] = true
		}
		valid = ensureTag(valid, f.FactType)

		env, envProblems := resolveEnvelope(&Fact{FactType: f.FactType, Assertion: f.Assertion, Subject: f.Subject,
			Status: f.Status, Data: data, Tags: valid}, ex.SourceType == SourcePrescriptionImage)
		if len(envProblems) > 0 {
			out.RejectedFacts++
			for _, p := range envProblems {
				out.Problems = append(out.Problems, fmt.Sprintf("fact %d: %s", i, p))
			}
			continue
		}
		valid = envelopeTags(valid, env, o)
		ts, tsSource := (&Fact{Data: data}).ClinicalTime(ex.DocumentDate, opts.ReceivedAt)
		checked := &Fact{FactType: f.FactType, RawName: rawName, Data: data, Tags: valid, Confidence: f.Confidence}
		quantity := QuantityOf(checked)
		review := SafetyReview(checked, env, quantity, tsSource, o)
		if opts.ReviewUnknowns {
			review = append(review, statedUnknowns(checked, env, o)...)
		}
		if len(review) > 0 {
			out.NeedsReview++
		}

		accepted[i] = len(out.Facts)
		if f.ID != "" {
			if _, dup := byID[f.ID]; dup {
				out.Problems = append(out.Problems, fmt.Sprintf("fact %d: duplicate id, links to it are ambiguous", i))
				byID[f.ID] = -1
			} else if _, clash := opts.ExistingRefs[f.ID]; clash {
				out.Problems = append(out.Problems, fmt.Sprintf("fact %d: id collides with an existing record ref", i))
			} else {
				byID[f.ID] = len(out.Facts)
			}
		}
		out.Facts = append(out.Facts, NewFact{
			LocalID:         f.ID,
			SourceIndex:     i,
			TS:              ts,
			TSSource:        tsSource,
			Assertion:       env.Assertion,
			Subject:         env.Subject,
			Status:          env.Status,
			Quantity:        quantity,
			ReviewReasons:   review,
			FactType:        f.FactType,
			RawName:         rawName,
			Data:            data,
			Tags:            valid,
			Confidence:      f.Confidence,
			ExternalCodes:   (&Fact{Data: data}).ExternalCodes(),
			PipelineVersion: opts.PipelineVersion,
			OntologyVersion: o.Version,
			ExtractionModel: opts.ExtractionModel,
		})
	}

	out.prepareLinks(ex, o, opts, accepted, byID)

	for t := range rejectedTags {
		out.RejectedTags = append(out.RejectedTags, t)
	}
	sort.Strings(out.RejectedTags)
	return out
}

func (out *Outcome) prepareLinks(ex *Extraction, o *Ontology, opts PrepareOptions, accepted []int, byID map[string]int) {
	rejectedTypes := map[string]bool{}
	seen := map[string]bool{}
	reject := func(i int, why string) {
		out.RejectedLinks++
		out.Problems = append(out.Problems, fmt.Sprintf("fact %d link: %s", i, why))
	}

	for i := range ex.Facts {
		for _, l := range ex.Facts[i].Links {
			out.LinksExtracted++
			src := accepted[i]
			if src < 0 {
				reject(i, "source fact rejected")
				continue
			}

			// Resolve the target: a fact in this extraction or an existing record fact
			target := strings.TrimSpace(l.Target)
			targetIndex, targetFactID, targetType := -1, "", ""
			if idx, ok := byID[target]; ok {
				if idx < 0 {
					reject(i, "ambiguous target id")
					continue
				}
				targetIndex, targetType = idx, out.Facts[idx].FactType
			} else if ref, ok := opts.ExistingRefs[target]; ok {
				targetFactID, targetType = ref.FactID, ref.FactType
			} else {
				reject(i, "unknown target")
				continue
			}
			if targetIndex == src {
				reject(i, "self link")
				continue
			}

			// Accept the canonical name or its inverse (flipping direction)
			name := strings.ToLower(strings.TrimSpace(l.Relationship))
			lt, ok := o.LinkType(name)
			sourceType := out.Facts[src].FactType
			flipped := false
			if !ok {
				lt, ok = o.inverseLinkType(name)
				flipped = ok
			}
			if !ok {
				rejectedTypes[name] = true
				reject(i, "unknown relationship")
				continue
			}
			from, to := sourceType, targetType
			if flipped {
				from, to = to, from
			}
			if !lt.Allows(from, to) {
				reject(i, fmt.Sprintf("%s does not connect %s to %s", lt.Type, from, to))
				continue
			}

			confidence := l.Confidence
			if confidence == 0 {
				confidence = out.Facts[src].Confidence
			}
			if math.IsNaN(confidence) || confidence < 0 || confidence > 1 {
				reject(i, "confidence out of range")
				continue
			}

			link := PreparedLink{SourceIndex: src, TargetIndex: targetIndex, TargetFactID: targetFactID,
				Type: lt.Type, Rationale: strings.TrimSpace(l.Rationale), Confidence: confidence}
			if flipped {
				link.SourceIndex, link.SourceFactID = targetIndex, targetFactID
				link.TargetIndex, link.TargetFactID = src, ""
			}
			key := fmt.Sprintf("%d|%s|%d|%s|%s", link.SourceIndex, link.SourceFactID, link.TargetIndex, link.TargetFactID, link.Type)
			if seen[key] {
				continue
			}
			seen[key] = true
			out.Links = append(out.Links, link)
		}
	}
	for t := range rejectedTypes {
		out.RejectedLinkTypes = append(out.RejectedLinkTypes, t)
	}
	sort.Strings(out.RejectedLinkTypes)
}

// inverseLinkType finds the link type whose inverse name is name
func (o *Ontology) inverseLinkType(name string) (LinkType, bool) {
	for _, l := range o.LinkTypes {
		if l.Inverse == name {
			return l, true
		}
	}
	return LinkType{}, false
}

// ensureTag puts tag first in tags if it is missing
func ensureTag(tags []string, tag string) []string {
	for _, t := range tags {
		if t == tag {
			return tags
		}
	}
	return append([]string{tag}, tags...)
}
