package clinical

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/no-emr/platform/pkg/db"
)

// SeedOntology upserts the ontology into canonical_tag, canonical_tag_relation
// and ontology_version in one transaction. Tags missing from the ontology are
// marked deprecated rather than deleted, because stored facts reference them.
// is_a relations are derived from parent_tags.
func SeedOntology(ctx context.Context, database db.DB, o *Ontology) error {
	return db.WithTransaction(ctx, database, func(tx db.Tx) error {
		ids := make([]string, 0, len(o.Tags))
		for _, t := range o.Tags {
			attrs, err := json.Marshal(nonNilMap(t.Attributes))
			if err != nil {
				return fmt.Errorf("marshal attributes for %s: %w", t.ID, err)
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO canonical_tag (tag_id, axis, category, display_name, definition, parent_tags,
				                           synonyms, examples, associated_organs, attributes, deprecated)
				VALUES ($1, $2, NULLIF($3, ''), $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11)
				ON CONFLICT (tag_id) DO UPDATE SET
					axis = EXCLUDED.axis, category = EXCLUDED.category, display_name = EXCLUDED.display_name,
					definition = EXCLUDED.definition, parent_tags = EXCLUDED.parent_tags, synonyms = EXCLUDED.synonyms,
					examples = EXCLUDED.examples, associated_organs = EXCLUDED.associated_organs,
					attributes = EXCLUDED.attributes, deprecated = EXCLUDED.deprecated`,
				t.ID, t.Axis, t.Category, t.DisplayName, t.Definition, nonNil(t.ParentTags),
				nonNil(t.Synonyms), nonNil(t.Examples), nonNil(t.AssociatedOrgans), string(attrs), t.Deprecated)
			if err != nil {
				return fmt.Errorf("upsert tag %s: %w", t.ID, err)
			}
			ids = append(ids, t.ID)
		}

		if _, err := tx.Exec(ctx, `UPDATE canonical_tag SET deprecated = TRUE WHERE NOT (tag_id = ANY($1))`, ids); err != nil {
			return fmt.Errorf("deprecate removed tags: %w", err)
		}

		// The only tag relations are the hierarchy. Clearing the table also
		// removes the interaction rules that earlier versions seeded.
		if _, err := tx.Exec(ctx, `DELETE FROM canonical_tag_relation`); err != nil {
			return fmt.Errorf("clear relations: %w", err)
		}
		for _, t := range o.Tags {
			for _, parent := range t.ParentTags {
				_, err := tx.Exec(ctx, `
					INSERT INTO canonical_tag_relation (source_tag, target_tag, relation_type)
					VALUES ($1, $2, 'is_a')
					ON CONFLICT (source_tag, target_tag, relation_type) DO NOTHING`, t.ID, parent)
				if err != nil {
					return fmt.Errorf("insert relation %s is_a %s: %w", t.ID, parent, err)
				}
			}
		}

		if _, err := tx.Exec(ctx, `DELETE FROM canonical_tag_code`); err != nil {
			return fmt.Errorf("clear code mappings: %w", err)
		}
		for _, m := range o.CodeMappings {
			_, err := tx.Exec(ctx, `
				INSERT INTO canonical_tag_code (tag_id, code_system, code, display, match, verified, ontology_version)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				m.Tag, m.System, m.Code, m.Display, m.Match, m.Verified, o.Version)
			if err != nil {
				return fmt.Errorf("insert code mapping %s %s %s: %w", m.Tag, m.System, m.Code, err)
			}
		}

		if _, err := tx.Exec(ctx, `UPDATE ontology_version SET is_current = FALSE WHERE is_current AND version <> $1`, o.Version); err != nil {
			return fmt.Errorf("clear current ontology version: %w", err)
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO ontology_version (version, source_sha256, is_current)
			VALUES ($1, $2, TRUE)
			ON CONFLICT (version) DO UPDATE SET source_sha256 = EXCLUDED.source_sha256, is_current = TRUE, deployed_at = NOW()`,
			o.Version, o.SourceSHA256)
		if err != nil {
			return fmt.Errorf("record ontology version: %w", err)
		}
		return nil
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
