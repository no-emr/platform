package clinical

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Quantity is a measured value as written plus its normalized form. Value and
// Unit are verbatim from the source; Normalized/NormUnit are computed here from
// a fixed conversion table, never by a model. Normalized is nil when the analyte
// or unit is not recognized.
type Quantity struct {
	Value      *float64 `json:"value,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	Normalized *float64 `json:"value_normalized,omitempty"`
	NormUnit   string   `json:"unit_normalized,omitempty"`
	// Analyte is the recognized measurement (e.g. glucose, creatinine); empty when unrecognized
	Analyte string `json:"analyte,omitempty"`
}

// analyte is one measurement the normalizer knows: its canonical (UCUM) unit and
// the factor to multiply a value in each accepted unit by to get the canonical unit
type analyte struct {
	name    string
	unit    string
	factors map[string]float64
	// convert handles non-linear conversions (HbA1c mmol/mol -> %, temperature)
	convert map[string]func(float64) float64
	// safety analytes need a recognized unit; an unrecognized one flags the fact for review
	safety bool
	// renal analytes feed the renal-function safety rule
	renal bool
}

// analytes, keyed by name. Canonical units follow common clinical reporting
// outside the US where it differs (mmol/L glucose, umol/L creatinine).
var analytes = map[string]analyte{
	"glucose": {name: "glucose", unit: "mmol/L", safety: true, factors: map[string]float64{
		"mmol/l": 1, "mg/dl": 1 / 18.016, "mg%": 1 / 18.016}},
	"creatinine": {name: "creatinine", unit: "umol/L", safety: true, renal: true, factors: map[string]float64{
		"umol/l": 1, "mg/dl": 88.42, "mmol/l": 1000}},
	"egfr": {name: "egfr", unit: "mL/min/{1.73_m2}", safety: true, renal: true, factors: map[string]float64{
		"ml/min/1.73m2": 1, "ml/min/1.73 m2": 1, "ml/min/{1.73_m2}": 1, "ml/min": 1, "ml/min/1.73m²": 1, "ml/min/1.73 m²": 1}},
	"hba1c": {name: "hba1c", unit: "%", safety: true, factors: map[string]float64{"%": 1},
		convert: map[string]func(float64) float64{"mmol/mol": func(v float64) float64 { return v/10.929 + 2.15 }}},
	"potassium": {name: "potassium", unit: "mmol/L", safety: true, factors: map[string]float64{"mmol/l": 1, "meq/l": 1}},
	"sodium":    {name: "sodium", unit: "mmol/L", safety: true, factors: map[string]float64{"mmol/l": 1, "meq/l": 1}},
	"hemoglobin": {name: "hemoglobin", unit: "g/dL", safety: true, factors: map[string]float64{
		"g/dl": 1, "g/l": 0.1, "mmol/l": 1.611}},
	"inr": {name: "inr", unit: "{INR}", safety: true, factors: map[string]float64{"": 1, "ratio": 1, "{inr}": 1, "inr": 1}},
	"total_cholesterol": {name: "total_cholesterol", unit: "mmol/L", factors: map[string]float64{
		"mmol/l": 1, "mg/dl": 1 / 38.67}},
	"ldl": {name: "ldl", unit: "mmol/L", factors: map[string]float64{"mmol/l": 1, "mg/dl": 1 / 38.67}},
	"hdl": {name: "hdl", unit: "mmol/L", factors: map[string]float64{"mmol/l": 1, "mg/dl": 1 / 38.67}},
	"triglycerides": {name: "triglycerides", unit: "mmol/L", factors: map[string]float64{
		"mmol/l": 1, "mg/dl": 1 / 88.57}},
	"urea": {name: "urea", unit: "mmol/L", renal: true, factors: map[string]float64{
		"mmol/l": 1, "mg/dl": 1 / 6.006}}, // urea mg/dL; BUN is converted separately
	"bun": {name: "bun", unit: "mmol/L", renal: true, factors: map[string]float64{"mmol/l": 1, "mg/dl": 1 / 2.801}},
	// Vitals
	"temperature": {name: "temperature", unit: "Cel", factors: map[string]float64{"c": 1, "°c": 1, "cel": 1, "celsius": 1},
		convert: map[string]func(float64) float64{
			"f": fToC, "°f": fToC, "degf": fToC, "fahrenheit": fToC}},
	"weight":     {name: "weight", unit: "kg", factors: map[string]float64{"kg": 1, "lb": 0.45359237, "lbs": 0.45359237, "g": 0.001}},
	"height":     {name: "height", unit: "cm", factors: map[string]float64{"cm": 1, "m": 100, "in": 2.54, "inch": 2.54, "inches": 2.54}},
	"heart_rate": {name: "heart_rate", unit: "/min", factors: map[string]float64{"bpm": 1, "/min": 1, "beats/min": 1}},
	"respiratory_rate": {name: "respiratory_rate", unit: "/min", factors: map[string]float64{
		"/min": 1, "breaths/min": 1, "bpm": 1, "rpm": 1}},
	"spo2": {name: "spo2", unit: "%", factors: map[string]float64{"%": 1}},
	"bmi":  {name: "bmi", unit: "kg/m2", factors: map[string]float64{"kg/m2": 1, "kg/m²": 1}},
}

func fToC(v float64) float64 { return (v - 32) * 5 / 9 }

// analyteNames maps words found in test names to analytes, checked in order
var analyteNames = []struct {
	pattern *regexp.Regexp
	analyte string
}{
	{regexp.MustCompile(`\begfr\b|glomerular filtration`), "egfr"},
	{regexp.MustCompile(`\b(hba1c|a1c|glycated|glycosylated|haemoglobin a1c|hemoglobin a1c)\b`), "hba1c"},
	{regexp.MustCompile(`\bcreatinine\b`), "creatinine"},
	{regexp.MustCompile(`\b(glucose|blood sugar|fbs|rbs|ppbs|fasting sugar)\b`), "glucose"},
	{regexp.MustCompile(`\bpotassium\b|^k\+?$|^serum k\+?$`), "potassium"},
	{regexp.MustCompile(`\bsodium\b|^na\+?$|^serum na\+?$`), "sodium"},
	{regexp.MustCompile(`\b(hemoglobin|haemoglobin|hgb|hb)\b`), "hemoglobin"},
	{regexp.MustCompile(`\binr\b`), "inr"},
	{regexp.MustCompile(`\bldl\b`), "ldl"},
	{regexp.MustCompile(`\bhdl\b`), "hdl"},
	{regexp.MustCompile(`\btriglycerides?\b|\btg\b`), "triglycerides"},
	{regexp.MustCompile(`cholesterol`), "total_cholesterol"},
	{regexp.MustCompile(`\bbun\b|blood urea nitrogen`), "bun"},
	{regexp.MustCompile(`\burea\b`), "urea"},
}

// vitalAnalytes maps VITAL_* tags and vital_type values to analytes
var vitalAnalytes = map[string]string{
	"VITAL_TEMPERATURE": "temperature", "VITAL_WEIGHT": "weight", "VITAL_HEIGHT": "height",
	"VITAL_HEART_RATE": "heart_rate", "VITAL_RESPIRATORY_RATE": "respiratory_rate", "VITAL_O2_SAT": "spo2",
	"VITAL_BMI": "bmi", "VITAL_GLUCOSE_FINGER": "glucose",
	"temperature": "temperature", "weight": "weight", "height": "height", "heart_rate": "heart_rate",
	"pulse": "heart_rate", "respiratory_rate": "respiratory_rate", "oxygen_saturation": "spo2", "o2_sat": "spo2",
	"spo2": "spo2", "bmi": "bmi", "blood_glucose": "glucose",
}

// identifyAnalyte finds the analyte a lab or vital fact measures
func identifyAnalyte(f *Fact) string {
	switch f.FactType {
	case "FACT_LAB":
		// The test name is checked alone first so short names ("K", "Na") match exactly
		for _, name := range []string{firstString(f.Data, "test_name", "analyte"), f.RawName} {
			name = strings.ToLower(strings.TrimSpace(name))
			for _, a := range analyteNames {
				if name != "" && a.pattern.MatchString(name) {
					return a.analyte
				}
			}
		}
	case "FACT_VITAL":
		if a := vitalAnalytes[strings.ToLower(firstString(f.Data, "vital_type"))]; a != "" {
			return a
		}
		for _, t := range f.Tags {
			if a := vitalAnalytes[t]; a != "" {
				return a
			}
		}
	}
	return ""
}

// QuantityOf reads value/unit from a lab or vital fact and normalizes them.
// It returns nil for facts without a numeric value.
func QuantityOf(f *Fact) *Quantity {
	if f.FactType != "FACT_LAB" && f.FactType != "FACT_VITAL" {
		return nil
	}
	value, ok := numberOf(f.Data["value"])
	if !ok {
		return nil
	}
	q := &Quantity{Value: &value, Unit: firstString(f.Data, "unit")}
	q.Analyte = identifyAnalyte(f)
	a, known := analytes[q.Analyte]
	if !known {
		return q
	}
	unit := normalizeUnitText(q.Unit)
	var n float64
	if factor, ok := a.factors[unit]; ok {
		n = value * factor
	} else if convert, ok := a.convert[unit]; ok {
		n = convert(value)
	} else {
		return q
	}
	n = math.Round(n*1000) / 1000
	q.Normalized, q.NormUnit = &n, a.unit
	return q
}

// normalizeUnitText lowercases a unit and removes spacing so "mg / dL" matches "mg/dl"
func normalizeUnitText(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.ReplaceAll(u, "µ", "u")
	u = strings.ReplaceAll(u, "μ", "u")
	u = strings.ReplaceAll(u, " /", "/")
	u = strings.ReplaceAll(u, "/ ", "/")
	u = strings.ReplaceAll(u, "^2", "2")
	return strings.TrimPrefix(u, "°") // "°C" and "C" are the same unit
}

// numberOf reads a JSON number or a numeric string. "<5" and "7,2" are not
// numeric: a decimal comma is never guessed at.
func numberOf(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}
