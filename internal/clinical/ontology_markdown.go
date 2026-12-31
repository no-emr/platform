package clinical

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

var (
	tagIDPattern     = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)
	versionPattern   = regexp.MustCompile(`^#\s.*\bv(\d+(\.\d+)*)\s*$`)
	linkTypePattern  = regexp.MustCompile(`^[a-z][a-z_]*[a-z]$`)
	categoryRowMatch = regexp.MustCompile(`^\|\s*\*\*(.+?)\*\*\s*\|`)
)

// listColumns are split on commas into string slices
var listColumns = map[string]string{
	"parent tags":       "parent_tags",
	"associated organs": "associated_organs",
	"examples":          "examples",
	"example text":      "examples",
	"includes":          "examples",
	"common tests":      "examples",
	"synonyms":          "synonyms",
}

// ParseTagMarkdown parses ontology/canonical-tags.md into an Ontology.
// Tags come from markdown table rows whose first cell is a tag ID; the axis is
// the tag prefix.
func ParseTagMarkdown(md []byte) (*Ontology, error) {
	sum := sha256.Sum256(md)
	o := &Ontology{SourceSHA256: hex.EncodeToString(sum[:])}

	var header []string
	category := ""
	scanner := bufio.NewScanner(bytes.NewReader(md))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())

		if o.Version == "" {
			if m := versionPattern.FindStringSubmatch(line); m != nil {
				o.Version = m[1]
			}
		}

		switch {
		case strings.HasPrefix(line, "#"):
			header = nil
			category = ""
			if strings.HasPrefix(line, "### ") {
				category = strings.TrimSpace(strings.TrimPrefix(line, "### "))
			}
			continue
		case !strings.HasPrefix(line, "|"):
			header = nil
			continue
		}

		if m := categoryRowMatch.FindStringSubmatch(line); m != nil {
			category = strings.TrimSpace(m[1])
			continue
		}

		cells := splitRow(line)
		if len(cells) == 0 || isSeparatorRow(cells) {
			continue
		}
		if strings.EqualFold(cells[0], "Link Type") || (strings.EqualFold(cells[0], "Tag") && len(cells) > 1 && strings.EqualFold(cells[1], "System")) {
			header = cells
			continue
		}
		if header != nil && strings.EqualFold(header[0], "Tag") {
			if len(cells) != 6 || !tagIDPattern.MatchString(cells[0]) {
				return nil, fmt.Errorf("line %d: code mapping rows need 6 columns: tag | system | code | display | match | verified", lineNo)
			}
			o.CodeMappings = append(o.CodeMappings, CodeMapping{
				Tag: cells[0], System: strings.ToLower(cells[1]), Code: cells[2], Display: cells[3],
				Match: strings.ToLower(cells[4]), Verified: strings.EqualFold(cells[5], "yes"),
			})
			continue
		}
		if header != nil && strings.EqualFold(header[0], "Link Type") {
			if len(cells) != 5 || !linkTypePattern.MatchString(cells[0]) {
				return nil, fmt.Errorf("line %d: link type rows need 5 columns: type | inverse | description | from | to", lineNo)
			}
			o.LinkTypes = append(o.LinkTypes, LinkType{
				Type: cells[0], Inverse: cells[1], Description: cells[2],
				From: splitList(cells[3]), To: splitList(cells[4]),
			})
			continue
		}
		if !tagIDPattern.MatchString(cells[0]) {
			// A non-tag row directly after a heading or blank line is a table header
			if strings.EqualFold(cells[0], "Tag ID") {
				header = cells
			}
			continue
		}
		if header == nil {
			// Rows in tables without a "Tag ID" header (e.g. the count appendix) are not tag definitions
			continue
		}

		tag := Tag{
			ID:       cells[0],
			Axis:     strings.SplitN(cells[0], "_", 2)[0],
			Category: category,
		}
		for i := 1; i < len(header) && i < len(cells); i++ {
			col := strings.ToLower(strings.TrimSpace(header[i]))
			val := strings.TrimSpace(cells[i])
			if val == "" || val == "—" || val == "-" {
				continue
			}
			switch col {
			case "display name":
				tag.DisplayName = val
			case "definition":
				tag.Definition = val
			default:
				if field, ok := listColumns[col]; ok {
					items := splitList(val)
					switch field {
					case "parent_tags":
						tag.ParentTags = append(tag.ParentTags, items...)
					case "associated_organs":
						tag.AssociatedOrgans = append(tag.AssociatedOrgans, items...)
					case "synonyms":
						tag.Synonyms = append(tag.Synonyms, items...)
					default:
						tag.Examples = append(tag.Examples, items...)
					}
					continue
				}
				if tag.Attributes == nil {
					tag.Attributes = make(map[string]string)
				}
				tag.Attributes[strings.ReplaceAll(col, " ", "_")] = val
			}
		}
		if tag.DisplayName == "" {
			return nil, fmt.Errorf("line %d: tag %s has no display name", lineNo, tag.ID)
		}
		o.Tags = append(o.Tags, tag)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan ontology markdown: %w", err)
	}
	if o.Version == "" {
		return nil, fmt.Errorf("ontology markdown has no version in its title (expected '# ... vX.Y')")
	}
	if len(o.Tags) == 0 {
		return nil, fmt.Errorf("ontology markdown contains no tags")
	}
	if err := o.build(); err != nil {
		return nil, err
	}
	return o, nil
}

// GenerateOntologyJSON converts canonical-tags.md into the tags.json bytes
func GenerateOntologyJSON(md []byte) ([]byte, error) {
	o, err := ParseTagMarkdown(md)
	if err != nil {
		return nil, err
	}
	return o.encode()
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isSeparatorRow(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}

func splitList(val string) []string {
	var out []string
	for _, item := range strings.Split(val, ",") {
		item = strings.TrimSpace(item)
		if item != "" && item != "—" {
			out = append(out, item)
		}
	}
	return out
}
