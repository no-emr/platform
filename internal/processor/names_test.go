package processor

import (
	"context"
	"strings"
	"testing"

	"github.com/no-emr/platform/pkg/events"
)

type fakeNames struct {
	name  string
	holds []string
}

func (f *fakeNames) RecordName(context.Context, string, string) (string, error) { return f.name, nil }
func (f *fakeNames) Hold(_ context.Context, _, sourceID, reason string) error {
	f.holds = append(f.holds, sourceID+"|"+reason)
	return nil
}

func withName(name string) string {
	return strings.Replace(rxExtraction, `{"source_type":"prescription_image",`, `{"source_type":"prescription_image","document_patient_name":"`+name+`",`, 1)
}

func TestDocument_WrongPersonIsHeld(t *testing.T) {
	tests := []struct {
		name, onDocument, ofRecord string
		confirmed                  bool
		held                       bool
	}{
		{"same person", "ASHA RAO", "Asha Rao", false, false},
		{"another person", "Ravi Kumar", "Asha Rao", false, true},
		{"owner confirmed it", "Ravi Kumar", "Asha Rao", true, false},
		{"no name on the record", "Ravi Kumar", "", false, false},
		{"no name on the document", "", "Asha Rao", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &fakeProvider{classify: "prescription_image", extract: withName(tt.onDocument)}
			writer := &fakeWriter{}
			names := &fakeNames{name: tt.ofRecord}
			d := newTestExtractor(t, provider, &fakeSources{}, writer).WithNameCheck(names)
			job := docJob()
			job.NameConfirmed = tt.confirmed
			res, err := d.Process(context.Background(), job, []byte("png"))
			if err != nil {
				t.Fatal(err)
			}
			if tt.held {
				if res.Status != events.StatusHeld || len(names.holds) != 1 || names.holds[0] != "src-1|wrong_person" || writer.facts != nil {
					t.Errorf("held: result %+v, holds %v, stored %d", res, names.holds, len(writer.facts))
				}
				return
			}
			if res.Status == events.StatusHeld || len(names.holds) != 0 || len(writer.facts) != 1 {
				t.Errorf("not held: result %+v, holds %v", res, names.holds)
			}
			if res.Extraction.DocumentPatientName != "" {
				t.Error("the name on the document is kept after the check")
			}
		})
	}
}
