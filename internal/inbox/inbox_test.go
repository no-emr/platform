package inbox

import "testing"

func TestNamesMatch(t *testing.T) {
	tests := []struct {
		doc, record string
		want        bool
	}{
		{"Asha Rao", "Asha Rao", true},
		{"RAO, ASHA", "Asha Rao", true},
		{"Mrs. A. Rao", "Asha Rao", true},
		{"José Núñez", "Jose Nunez", true},
		{"Asha", "Asha Rao", true},
		{"", "Asha Rao", true},    // no name on the document
		{"Asha Rao", "", true},    // no name on the record
		{"Mr.", "Asha Rao", true}, // only a title
		{"Ravi Kumar", "Asha Rao", false},
		{"Dr. Ravi Kumar", "Dr. Asha Rao", false}, // a shared title is not a shared name
		{"R. K.", "Asha Rao", true},               // initials alone tell nothing
	}
	for _, tt := range tests {
		if got := NamesMatch(tt.doc, tt.record); got != tt.want {
			t.Errorf("NamesMatch(%q, %q) = %v, want %v", tt.doc, tt.record, got, tt.want)
		}
	}
}
