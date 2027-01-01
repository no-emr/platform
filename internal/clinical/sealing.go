package clinical

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Vault purposes for facts: they match pkg/vault and must not change, since
// they are bound into stored ciphertext and blind indexes
const (
	purposeFact      = "patient_fact"
	purposeFactGroup = "fact_group"
)

// SealedFact is the encrypted form of a fact's wording and details, with the
// columns the current-state views group and filter on
type SealedFact struct {
	RawName, Data []byte
	GroupKey      string
	EndDate       *time.Time
}

// SealFact seals a stored fact whose data is JSON text (the backfill of facts
// written before encryption)
func SealFact(ctx context.Context, s Sealer, tenantID, factID, factType, rawName string, dataJSON []byte) (*SealedFact, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(dataJSON, &data); err != nil {
		return nil, fmt.Errorf("decode data: %w", err)
	}
	return seal(ctx, s, tenantID, factID, factType, rawName, data)
}

// seal encrypts raw_name and data under the record's data key, each bound to
// the fact ID and field, and computes the grouping blind index
func seal(ctx context.Context, s Sealer, tenantID, factID, factType, rawName string, data map[string]interface{}) (*SealedFact, error) {
	plain, err := json.Marshal(nonNilData(data))
	if err != nil {
		return nil, fmt.Errorf("marshal data: %w", err)
	}
	out := &SealedFact{EndDate: EndDate(factType, data)}
	if out.RawName, err = s.Seal(ctx, tenantID, purposeFact, factID+":raw_name", []byte(rawName)); err != nil {
		return nil, fmt.Errorf("seal raw_name: %w", err)
	}
	if out.Data, err = s.Seal(ctx, tenantID, purposeFact, factID+":data", plain); err != nil {
		return nil, fmt.Errorf("seal data: %w", err)
	}
	if name := GroupName(factType, rawName, data); name != "" {
		if out.GroupKey, err = s.BlindIndex(ctx, tenantID, purposeFactGroup, factType+"|"+name); err != nil {
			return nil, fmt.Errorf("group key: %w", err)
		}
	}
	return out, nil
}

// RationaleRecord is the vault record a link's rationale is sealed under,
// binding the ciphertext to the link
func RationaleRecord(linkID string) string { return linkID + ":rationale" }

// SealRationale encrypts a link's rationale under the record's data key; an
// empty rationale stays empty (nil)
func SealRationale(ctx context.Context, s Sealer, tenantID, linkID, rationale string) ([]byte, error) {
	if rationale == "" {
		return nil, nil
	}
	enc, err := s.Seal(ctx, tenantID, purposeFact, RationaleRecord(linkID), []byte(rationale))
	if err != nil {
		return nil, fmt.Errorf("seal rationale: %w", err)
	}
	return enc, nil
}

// GroupName is the name a current-state view groups a fact by: a medication by
// its INN, else its name as written; a condition by its name; an allergy by its
// allergen. Lowercased and trimmed; empty for other fact types.
func GroupName(factType, rawName string, data map[string]interface{}) string {
	var fields []string
	switch factType {
	case "FACT_MEDICATION":
		fields = []string{"drug_name_inn", "drug_name_raw"}
	case "FACT_CONDITION":
		fields = []string{"condition_raw"}
	case "FACT_ALLERGY":
		fields = []string{"allergen"}
	default:
		return ""
	}
	name := rawName
	for _, f := range fields {
		if v, ok := data[f].(string); ok && v != "" {
			name = v
			break
		}
	}
	return strings.ToLower(strings.TrimSpace(name))
}

// EndDate is a medication's stated end date, when data.end_date is a valid
// date (YYYY-MM-DD, optionally followed by a time); nil otherwise
func EndDate(factType string, data map[string]interface{}) *time.Time {
	if factType != "FACT_MEDICATION" {
		return nil
	}
	v, _ := data["end_date"].(string)
	if len(v) < 10 {
		return nil
	}
	d, err := time.Parse("2006-01-02", v[:10])
	if err != nil {
		return nil
	}
	return &d
}
