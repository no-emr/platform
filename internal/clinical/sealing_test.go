package clinical

import (
	"testing"
)

func TestGroupName(t *testing.T) {
	tests := []struct {
		factType, raw string
		data          map[string]interface{}
		want          string
	}{
		{"FACT_MEDICATION", "Glycomet 500", map[string]interface{}{"drug_name_inn": "Metformin", "drug_name_raw": "Glycomet"}, "metformin"},
		{"FACT_MEDICATION", "Glycomet 500", map[string]interface{}{"drug_name_raw": " Glycomet "}, "glycomet"},
		{"FACT_MEDICATION", "Tab X", map[string]interface{}{"drug_name_inn": ""}, "tab x"},
		{"FACT_CONDITION", "Type 2 DM", map[string]interface{}{"condition_raw": "Diabetes"}, "diabetes"},
		{"FACT_ALLERGY", "Allergic to penicillin", map[string]interface{}{"allergen": "Penicillin"}, "penicillin"},
		{"FACT_ALLERGY", "Penicillin", nil, "penicillin"},
		{"FACT_LAB", "HbA1c 7.2%", map[string]interface{}{"test_name": "HbA1c"}, ""},
	}
	for _, tt := range tests {
		if got := GroupName(tt.factType, tt.raw, tt.data); got != tt.want {
			t.Errorf("GroupName(%s, %q) = %q, want %q", tt.factType, tt.raw, got, tt.want)
		}
	}
}

func TestEndDate(t *testing.T) {
	tests := []struct {
		factType string
		value    interface{}
		want     string
	}{
		{"FACT_MEDICATION", "2026-03-01", "2026-03-01"},
		{"FACT_MEDICATION", "2026-03-01T10:00:00Z", "2026-03-01"},
		{"FACT_MEDICATION", "next week", ""},
		{"FACT_MEDICATION", "2026-02-30", ""},
		{"FACT_MEDICATION", 20260301, ""},
		{"FACT_CONDITION", "2026-03-01", ""},
	}
	for _, tt := range tests {
		got := EndDate(tt.factType, map[string]interface{}{"end_date": tt.value})
		if (got == nil) != (tt.want == "") || (got != nil && got.Format("2006-01-02") != tt.want) {
			t.Errorf("EndDate(%s, %v) = %v, want %q", tt.factType, tt.value, got, tt.want)
		}
	}
}
