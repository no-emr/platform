// Package hl7v2 reads HL7 version 2 messages (ER7, the pipe-delimited
// encoding) into facts by code, as internal/fhir does for FHIR bundles: lab
// and other results (OBX), allergies (AL1), diagnoses (DG1) and vaccines
// given (RXA). The model is asked only for tags afterwards. The patient's
// name (PID-5) goes only to DocumentPatientName, for the wrong-person check.
//
// It does no networking: an MLLP listener or an interface engine that
// receives messages posts them to the API as documents.
package hl7v2

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/no-emr/platform/internal/clinical"
)

// ErrNotHL7 is returned for input that does not start with an MSH segment
var ErrNotHL7 = errors.New("not an HL7 v2 message")

// MaxSegments bounds the segments read from one message
const MaxSegments = 20000

// Provenance names this reader in each fact's extraction model
const Provenance = "code:hl7v2"

// Mapped is a message read into facts
type Mapped struct {
	Extraction *clinical.Extraction
	// MessageType is MSH-9, such as ORU^R01
	MessageType string
	// NotMapped counts segments by name that no fact type holds here
	NotMapped map[string]int
	// Withdrawn counts results and vaccines the source marked as wrong or deleted
	Withdrawn int
}

// IsMIME reports whether mimeType names HL7 v2 in ER7
func IsMIME(mimeType string) bool {
	switch strings.ToLower(mimeType) {
	case "application/hl7-v2", "x-application/hl7-v2+er7", "application/x-hl7", "application/edi-hl7v2":
		return true
	}
	return false
}

// Looks reports whether data starts like an HL7 v2 message
func Looks(data []byte) bool {
	s := strings.TrimLeft(string(data[:min(len(data), 16)]), "\ufeff \t\r\n")
	return len(s) >= 4 && strings.HasPrefix(s, "MSH") && !isAlnum(s[3])
}

// codeKeys are the data fields external codes are kept in, by HL7 table 0396
// coding system
var codeKeys = map[string]string{
	"LN":     "loinc",
	"SCT":    "snomed",
	"SNM":    "snomed",
	"I10":    "icd10",
	"I10C":   "icd10",
	"ICD10":  "icd10",
	"I10CM":  "icd10",
	"RXNORM": "rxnorm",
	"RXN":    "rxnorm",
	"CVX":    "cvx",
	"NDC":    "ndc",
	"CPT4":   "cpt",
	"C4":     "cpt",
	"WC":     "atc",
	"ATC":    "atc",
}

// segments that carry no clinical fact: routing, identity, visit and notes
var structural = map[string]bool{
	"MSH": true, "SFT": true, "EVN": true, "PID": true, "PD1": true, "NK1": true, "PV1": true, "PV2": true,
	"ORC": true, "OBR": true, "NTE": true, "SPM": true, "TQ1": true, "MSA": true, "ERR": true, "ROL": true,
	"IN1": true, "IN2": true, "GT1": true, "TXA": true, "ZPI": true,
}

type encoding struct {
	field, component, repetition, escape, subcomponent byte
}

type segment struct {
	name   string
	fields []string // fields[n] is field n; for MSH, fields[1] is the separator
}

// field returns field n, or ""
func (s segment) field(n int) string {
	if n < len(s.fields) {
		return s.fields[n]
	}
	return ""
}

// Map reads one HL7 v2 message
func Map(raw []byte) (*Mapped, error) {
	text := strings.TrimLeft(string(raw), "\ufeff \t\r\n")
	if !Looks([]byte(text)) {
		return nil, ErrNotHL7
	}
	enc := encoding{field: text[3], component: '^', repetition: '~', escape: '\\', subcomponent: '&'}
	// MSH-2: component, repetition, escape and subcomponent characters
	if end := strings.IndexByte(text[4:], enc.field); end >= 0 {
		chars := text[4 : 4+end]
		for i, p := range []*byte{&enc.component, &enc.repetition, &enc.escape, &enc.subcomponent} {
			if i < len(chars) {
				*p = chars[i]
			}
		}
	}

	var segs []segment
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' }) {
		line = strings.TrimSpace(line)
		if len(line) < 3 {
			continue
		}
		if len(segs) == MaxSegments {
			return nil, fmt.Errorf("message has more than %d segments", MaxSegments)
		}
		parts := strings.Split(line, string(enc.field))
		s := segment{name: parts[0]}
		if s.name == "MSH" {
			// MSH-1 is the separator itself, so MSH-n is parts[n-1]
			s.fields = append([]string{"MSH", string(enc.field)}, parts[1:]...)
		} else {
			s.fields = parts
		}
		segs = append(segs, s)
	}
	if len(segs) == 0 || segs[0].name != "MSH" {
		return nil, ErrNotHL7
	}

	out := &Mapped{NotMapped: map[string]int{}}
	ex := &clinical.Extraction{SourceType: clinical.SourceHL7v2, Facts: []clinical.Fact{}}
	msh := segs[0]
	out.MessageType = strings.Join(nonEmpty(enc.components(msh.field(9))), "^")
	ex.DocumentDate = day(msh.field(7))

	var order segment // the OBR the following results belong to
	add := func(f *clinical.Fact) {
		if f == nil {
			return
		}
		f.ID = fmt.Sprintf("hl7_%d", len(ex.Facts)+1)
		f.Tags = []string{f.FactType}
		f.Confidence = 1
		ex.Facts = append(ex.Facts, *f)
	}
	for _, s := range segs {
		switch s.name {
		case "PID":
			if ex.DocumentPatientName == "" {
				ex.DocumentPatientName = enc.personName(s.field(5))
			}
		case "OBR":
			order = s
		case "OBX":
			f, withdrawn := enc.result(s, order)
			if withdrawn {
				out.Withdrawn++
				continue
			}
			if f == nil {
				out.NotMapped["OBX"]++
			}
			add(f)
		case "AL1":
			f := enc.allergy(s)
			if f == nil {
				out.NotMapped["AL1"]++
			}
			add(f)
		case "DG1":
			f := enc.diagnosis(s)
			if f == nil {
				out.NotMapped["DG1"]++
			}
			add(f)
		case "RXA":
			f, withdrawn := enc.vaccine(s)
			if withdrawn {
				out.Withdrawn++
				continue
			}
			if f == nil {
				out.NotMapped["RXA"]++
			}
			add(f)
		default:
			if !structural[s.name] {
				out.NotMapped[s.name]++
			}
		}
	}
	ex.Notes = notes(len(ex.Facts), out)
	out.Extraction = ex
	return out, nil
}

// result reads an OBX. withdrawn is true for a result the source marked as
// wrong (W) or deleted (D).
func (e encoding) result(s, order segment) (*clinical.Fact, bool) {
	switch strings.ToUpper(strings.TrimSpace(s.field(11))) {
	case "W", "D":
		return nil, true
	case "X": // the result could not be obtained: nothing was measured
		return nil, false
	}
	code := e.coded(s.field(3))
	name := code.wording()
	if name == "" {
		return nil, false
	}
	f := &clinical.Fact{FactType: "FACT_LAB", RawName: name, Data: code.codes()}
	f.Data["test_name"] = name
	if panel := e.coded(order.field(4)).wording(); panel != "" && panel != name {
		f.Data["panel"] = panel
	}

	reps := e.repetitions(s.field(5))
	var values []string
	for _, r := range reps {
		switch strings.ToUpper(s.field(2)) {
		case "CE", "CWE", "CNE", "CF":
			if w := e.coded(r).wording(); w != "" {
				values = append(values, w)
			}
		case "SN": // structured numeric: comparator^num1^separator^num2
			if v := strings.Join(e.unescapeAll(e.components(r)), ""); v != "" {
				values = append(values, v)
			}
		default:
			if v := strings.TrimSpace(e.unescape(r)); v != "" {
				values = append(values, v)
			}
		}
	}
	value := strings.Join(values, "; ")
	if value == "" {
		return nil, false
	}
	if n, err := strconv.ParseFloat(value, 64); err == nil && strings.EqualFold(s.field(2), "NM") {
		f.Data["value"] = n
	} else {
		f.Data["value_text"] = value // as written: "<5", "positive", a text result
	}
	unit := e.coded(s.field(6))
	if u := unit.id; u != "" {
		put(f.Data, "unit", u)
	} else {
		put(f.Data, "unit", unit.text)
	}
	put(f.Data, "reference_range", strings.TrimSpace(e.unescape(s.field(7))))
	put(f.Data, "interpretation", interpretation(s.field(8)))
	date := day(s.field(14))
	if date == "" {
		date = day(order.field(7))
	}
	put(f.Data, "collection_date", date)
	if strings.EqualFold(strings.TrimSpace(s.field(11)), "P") {
		f.Data["result_status"] = "preliminary"
	}
	return f, false
}

// interpretation maps OBX-8 abnormal flags (HL7 table 0078) to the fact's
// interpretation; a flag not listed here is not carried
func interpretation(flags string) string {
	switch strings.ToUpper(strings.TrimSpace(strings.SplitN(flags, "~", 2)[0])) {
	case "N":
		return "normal"
	case "H":
		return "high"
	case "L":
		return "low"
	case "HH", ">":
		return "critical_high"
	case "LL", "<":
		return "critical_low"
	}
	return ""
}

func (e encoding) allergy(s segment) *clinical.Fact {
	code := e.coded(s.field(3))
	name := code.wording()
	if name == "" {
		return nil
	}
	f := &clinical.Fact{FactType: "FACT_ALLERGY", RawName: name, Assertion: "present", Status: "active", Data: code.codes()}
	f.Data["allergen"] = name
	switch strings.ToUpper(e.coded(s.field(4)).id) {
	case "SV":
		f.Data["severity"] = "severe"
	case "MO":
		f.Data["severity"] = "moderate"
	case "MI":
		f.Data["severity"] = "mild"
	}
	var reactions []string
	for _, r := range e.repetitions(s.field(5)) {
		if w := strings.TrimSpace(e.unescape(r)); w != "" {
			reactions = append(reactions, w)
		}
	}
	put(f.Data, "reaction", strings.Join(reactions, ", "))
	put(f.Data, "date", day(s.field(6)))
	return f
}

func (e encoding) diagnosis(s segment) *clinical.Fact {
	code := e.coded(s.field(3))
	name := code.wording()
	if name == "" {
		name = strings.TrimSpace(e.unescape(s.field(4))) // DG1-4, the older free-text description
	}
	if name == "" {
		return nil
	}
	f := &clinical.Fact{FactType: "FACT_CONDITION", RawName: name, Assertion: "present", Status: "unknown", Data: code.codes()}
	// DG1-6 (table 0052): admitting and working diagnoses are not yet settled
	switch strings.ToUpper(e.coded(s.field(6)).id) {
	case "A", "W":
		f.Assertion = "possible"
	}
	put(f.Data, "date", day(s.field(5)))
	return f
}

// vaccine reads an RXA. withdrawn is true for an administration the source
// deleted (RXA-21 D).
func (e encoding) vaccine(s segment) (*clinical.Fact, bool) {
	if strings.EqualFold(strings.TrimSpace(s.field(21)), "D") {
		return nil, true
	}
	code := e.coded(s.field(5))
	name := code.wording()
	if name == "" || code.id == "998" { // CVX 998: no vaccine administered
		return nil, false
	}
	f := &clinical.Fact{FactType: "FACT_IMMUNIZATION", RawName: name, Data: code.codes()}
	switch strings.ToUpper(strings.TrimSpace(s.field(20))) {
	case "", "CP", "PA":
		f.Assertion = "present"
	case "RE", "NA":
		f.Assertion = "absent"
	default:
		f.Assertion = "unknown"
	}
	put(f.Data, "date_administered", day(s.field(3)))
	return f, false
}

// coded is a CE, CWE or CNE value: identifier^text^coding system, with an
// alternate triplet in components 4 to 6
type coded struct {
	id, text, system       string
	altID, altText, altSys string
}

func (e encoding) coded(v string) coded {
	c := e.unescapeAll(e.components(strings.SplitN(v, string(e.repetition), 2)[0]))
	get := func(i int) string {
		if i < len(c) {
			return strings.TrimSpace(c[i])
		}
		return ""
	}
	return coded{get(0), get(1), get(2), get(3), get(4), get(5)}
}

// wording is the source's text: its text, else the alternate text, else
// the code with its system
func (c coded) wording() string {
	for _, t := range []string{c.text, c.altText} {
		if t != "" {
			return t
		}
	}
	for _, p := range [][2]string{{c.id, c.system}, {c.altID, c.altSys}} {
		if p[0] != "" {
			if key := codeKeys[strings.ToUpper(p[1])]; key != "" {
				return strings.ToUpper(key) + " " + p[0]
			}
			return p[0]
		}
	}
	return ""
}

// codes keeps the codes the source gave, in the data fields the store reads
func (c coded) codes() map[string]interface{} {
	data := map[string]interface{}{}
	for _, p := range [][2]string{{c.id, c.system}, {c.altID, c.altSys}} {
		if key := codeKeys[strings.ToUpper(p[1])]; key != "" && p[0] != "" {
			if _, seen := data[key]; !seen {
				data[key] = p[0]
			}
		}
	}
	return data
}

// personName reads an XPN: family^given^middle^suffix^prefix
func (e encoding) personName(v string) string {
	c := e.unescapeAll(e.components(strings.SplitN(v, string(e.repetition), 2)[0]))
	var parts []string
	for _, i := range []int{1, 2, 0} {
		if i < len(c) && strings.TrimSpace(c[i]) != "" {
			parts = append(parts, strings.TrimSpace(strings.Split(c[i], string(e.subcomponent))[0]))
		}
	}
	return strings.Join(parts, " ")
}

func (e encoding) components(v string) []string {
	return strings.Split(v, string(e.component))
}

func (e encoding) repetitions(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, string(e.repetition))
}

func (e encoding) unescapeAll(vs []string) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = e.unescape(v)
	}
	return out
}

// unescape resolves the HL7 escape sequences for delimiters and line
// breaks; other sequences (formatting, character sets) are dropped
func (e encoding) unescape(v string) string {
	esc := e.escape
	if strings.IndexByte(v, esc) < 0 {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != esc {
			b.WriteByte(v[i])
			continue
		}
		end := strings.IndexByte(v[i+1:], esc)
		if end < 0 {
			b.WriteString(v[i:])
			break
		}
		seq := v[i+1 : i+1+end]
		i += end + 1
		switch {
		case seq == "F":
			b.WriteByte(e.field)
		case seq == "S":
			b.WriteByte(e.component)
		case seq == "T":
			b.WriteByte(e.subcomponent)
		case seq == "R":
			b.WriteByte(e.repetition)
		case seq == "E":
			b.WriteByte(esc)
		case seq == ".br":
			b.WriteByte('\n')
		case strings.HasPrefix(seq, "X"):
			for j := 1; j+1 < len(seq); j += 2 {
				if n, err := strconv.ParseUint(seq[j:j+2], 16, 8); err == nil && n >= 0x20 && n < 0x7f {
					b.WriteByte(byte(n))
				}
			}
		}
	}
	return b.String()
}

// notes says what was read, by count and segment name only
func notes(facts int, m *Mapped) string {
	s := fmt.Sprintf("Read %d facts from an HL7 v2 message by code.", facts)
	if m.MessageType != "" {
		s = fmt.Sprintf("Read %d facts from an HL7 v2 %s message by code.", facts, m.MessageType)
	}
	if m.Withdrawn > 0 {
		s += fmt.Sprintf(" Skipped %d entries the source marked as wrong or deleted.", m.Withdrawn)
	}
	if len(m.NotMapped) > 0 {
		var kinds []string
		for k := range m.NotMapped {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		parts := make([]string, len(kinds))
		for i, k := range kinds {
			parts[i] = fmt.Sprintf("%s %d", k, m.NotMapped[k])
		}
		s += " Not read: " + strings.Join(parts, ", ") + "."
	}
	return s
}

// day is the date part of an HL7 DTM (YYYY[MM[DD[HH...]]]); a year or month
// alone is not a day and stays out
func day(v string) string {
	v = strings.TrimSpace(strings.SplitN(v, "^", 2)[0])
	if len(v) < 8 {
		return ""
	}
	for _, c := range v[:8] {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return v[:4] + "-" + v[4:6] + "-" + v[6:8]
}

func put(data map[string]interface{}, key, value string) {
	if value != "" {
		if _, set := data[key]; !set {
			data[key] = value
		}
	}
}

func nonEmpty(vs []string) []string {
	var out []string
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
