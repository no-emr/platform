package clinical

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/google/uuid"

	"github.com/no-emr/platform/pkg/db"
)

// NewFact is a validated fact ready to be stored
type NewFact struct {
	// LocalID is the extraction-scoped id the model gave the fact (not the fact_id)
	LocalID string
	// SourceIndex is the fact's position in its source extraction or request
	SourceIndex int
	TS          time.Time
	// TSSource says where TS came from: stated, document or received
	TSSource  string
	Assertion string
	Subject   string
	// Status is empty for fact types without a clinical status
	Status   string
	Quantity *Quantity
	// ReviewReasons are failed safety-critical rules; non-empty means needs_review
	ReviewReasons    []string
	FactType         string
	RawName          string
	Data             map[string]interface{}
	Tags             []string
	Confidence       float64
	ExternalCodes    map[string]string
	PipelineVersion  string
	OntologyVersion  string
	ExtractionModel  string
	SupersedesFactID string
	// RecordedBy identifies the API key or token that wrote the fact outside extraction
	RecordedBy string
}

// StoredFact is a patient_fact row
type StoredFact struct {
	FactID           string                 `json:"fact_id"`
	PatientID        string                 `json:"patient_id"`
	SourceID         string                 `json:"source_id"`
	TS               time.Time              `json:"ts"`
	FactType         string                 `json:"fact_type"`
	RawName          string                 `json:"raw_name"`
	Data             map[string]interface{} `json:"data"`
	Tags             []string               `json:"tags"`
	Confidence       float64                `json:"confidence"`
	ExternalCodes    map[string]string      `json:"external_codes,omitempty"`
	SupersedesFactID string                 `json:"supersedes_fact_id,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	// Envelope
	Assertion     string    `json:"assertion"`
	Subject       string    `json:"subject"`
	Status        string    `json:"status,omitempty"`
	TSSource      string    `json:"ts_source"`
	Quantity      *Quantity `json:"quantity,omitempty"`
	NeedsReview   bool      `json:"needs_review"`
	ReviewReasons []string  `json:"review_reasons,omitempty"`
	LocalID       string    `json:"local_id,omitempty"`
	// Review is the latest decision a person made about the fact: confirmed,
	// corrected or rejected; empty when nobody has reviewed it
	Review string `json:"review,omitempty"`

	// As read, before open: the sealed wording and details
	rawNameEnc, dataEnc []byte
}

// NewLink is a validated link between two stored facts
type NewLink struct {
	// LinkID is optional; one is chosen when empty
	LinkID          string
	SourceFactID    string
	TargetFactID    string
	Type            string
	Rationale       string
	Confidence      float64
	Origin          string // extraction | agent | clinician | api
	SourceID        string // document that stated the link
	OntologyVersion string
	RecordedBy      string
	// RetractsLinkID makes this row a retraction of an earlier link
	RetractsLinkID string
}

// StoredLink is an effective link (endpoints resolved to their latest versions)
type StoredLink struct {
	LinkID       string    `json:"link_id"`
	SourceFactID string    `json:"source_fact_id"`
	TargetFactID string    `json:"target_fact_id"`
	Type         string    `json:"link_type"`
	Rationale    string    `json:"rationale,omitempty"`
	Confidence   float64   `json:"confidence"`
	Origin       string    `json:"origin"`
	SourceID     string    `json:"source_id,omitempty"`
	RecordedBy   string    `json:"recorded_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// FactQuery filters patient facts. Tenant and patient are required.
type FactQuery struct {
	TenantID  string
	PatientID string
	// SourceID restricts to facts from one source document
	SourceID  string
	FactTypes []string
	// TagsAny: fact has at least one of these tags
	TagsAny []string
	// TagsAllGroups: for every group, the fact has at least one tag from it.
	// A group is typically one requested tag expanded to its descendants.
	TagsAllGroups [][]string
	// TagsExclude: fact has none of these tags
	TagsExclude []string
	// Assertions restricts polarity (present, absent, possible, unknown); when empty,
	// absent facts are excluded unless IncludeNegated is set
	Assertions        []string
	Start             *time.Time
	End               *time.Time
	MinConfidence     float64
	IncludeSuperseded bool
	ExcludeHistorical bool
	IncludeNegated    bool
	// NeedsReviewOnly returns only facts flagged by a safety-critical rule
	NeedsReviewOnly bool
	OrderBy         string
	Limit           int
	Offset          int
}

// Order options accepted by QueryFacts
var factOrders = map[string]string{
	"":                "ts DESC, created_at DESC",
	"ts DESC":         "ts DESC, created_at DESC",
	"ts ASC":          "ts ASC, created_at ASC",
	"confidence DESC": "confidence DESC, ts DESC",
	"fact_type ASC":   "fact_type ASC, ts DESC",
	// source_index ASC returns a source's facts in the order they were submitted
	"source_index ASC": "source_index ASC NULLS LAST, created_at ASC",
}

// FactStore persists and queries patient facts. Every method is tenant-scoped.
type FactStore interface {
	// InsertFacts appends facts inside tx (which must already be tenant-scoped)
	InsertFacts(ctx context.Context, tx db.Tx, tenantID, patientID, sourceID string, facts []NewFact) ([]string, error)
	// QueryFacts returns matching facts and the total count before limit/offset
	QueryFacts(ctx context.Context, q FactQuery) ([]StoredFact, int, error)
	// InsertLinks appends links inside tx (which must already be tenant-scoped)
	InsertLinks(ctx context.Context, tx db.Tx, tenantID, patientID string, links []NewLink) error
	// LinksFor returns effective links that touch any of factIDs
	LinksFor(ctx context.Context, tenantID, patientID string, factIDs []string) ([]StoredLink, error)
	// FactsByID returns the given facts (any version) for the patient
	FactsByID(ctx context.Context, tenantID, patientID string, factIDs []string) ([]StoredFact, error)
	// CurrentMedications, ActiveConditions and Allergies read the derived views
	CurrentMedications(ctx context.Context, tenantID, patientID string) ([]StoredFact, error)
	ActiveConditions(ctx context.Context, tenantID, patientID string) ([]StoredFact, error)
	Allergies(ctx context.Context, tenantID, patientID string) ([]StoredFact, error)
}

// FactSealer seals and opens facts' wording and details (implemented by vault.Vault)
type FactSealer interface {
	Sealer
	Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error)
}

// PostgresFactStore implements FactStore. Each fact's wording and details are
// stored only encrypted under the record's keys, bound to the fact ID.
type PostgresFactStore struct {
	db     db.DB
	sealer FactSealer
}

// NewPostgresFactStore creates a fact store that seals with sealer; a nil
// sealer can neither write nor read facts
func NewPostgresFactStore(database db.DB, sealer FactSealer) *PostgresFactStore {
	return &PostgresFactStore{db: database, sealer: sealer}
}

const factColumns = `fact_id, patient_id, source_id, ts, fact_type, raw_name_enc, data_enc, tags, confidence,
	external_codes, COALESCE(supersedes_fact_id::text, ''), created_at,
	assertion, subject, COALESCE(clinical_status, ''), ts_source, value_num, COALESCE(unit_raw, ''),
	value_norm, COALESCE(unit_norm, ''), COALESCE(analyte, ''), needs_review, review_reasons, COALESCE(local_id, '')`

// InsertFacts appends facts. It never updates existing rows.
func (s *PostgresFactStore) InsertFacts(ctx context.Context, tx db.Tx, tenantID, patientID, sourceID string, facts []NewFact) ([]string, error) {
	if s.sealer == nil {
		return nil, errors.New("insert facts: no keys to seal them with")
	}
	ids := make([]string, 0, len(facts))
	for i, f := range facts {
		codes, err := json.Marshal(nonNilMap(f.ExternalCodes))
		if err != nil {
			return nil, fmt.Errorf("fact %d: marshal external codes: %w", i, err)
		}

		subject := f.Subject
		if subject == "" {
			subject = SubjectPatient
		}
		tsSource := f.TSSource
		if tsSource == "" {
			tsSource = TSReceived
		}
		q := f.Quantity
		if q == nil {
			q = &Quantity{}
		}
		// The ID is chosen here so the ciphertext can be bound to it
		id := uuid.NewString()
		sealed, err := seal(ctx, s.sealer, tenantID, id, f.FactType, f.RawName, f.Data)
		if err != nil {
			return nil, fmt.Errorf("fact %d: %w", i, err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO patient_fact (fact_id, tenant_id, patient_id, source_id, ts, fact_type, tags,
			                          confidence, external_codes, pipeline_version, ontology_version,
			                          extraction_model, supersedes_fact_id, recorded_by,
			                          assertion, subject, clinical_status, ts_source, value_num, unit_raw,
			                          value_norm, unit_norm, analyte, needs_review, review_reasons, local_id, source_index,
			                          raw_name_enc, data_enc, group_key, end_date)
			VALUES ($27, $1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), NULLIF($10, ''), NULLIF($11, ''),
			        NULLIF($12, '')::uuid, NULLIF($13, ''),
			        $14, $15, NULLIF($16, ''), $17, $18, NULLIF($19, ''), $20, NULLIF($21, ''), NULLIF($22, ''),
			        $23, $24, NULLIF($25, ''), $26, $28, $29, NULLIF($30, ''), $31)`,
			tenantID, patientID, sourceID, f.TS, f.FactType, f.Tags,
			f.Confidence, string(codes), f.PipelineVersion, f.OntologyVersion, f.ExtractionModel,
			f.SupersedesFactID, f.RecordedBy,
			f.Assertion, subject, f.Status, tsSource, q.Value, q.Unit, q.Normalized, q.NormUnit, q.Analyte,
			len(f.ReviewReasons) > 0, nonNil(f.ReviewReasons), f.LocalID, f.SourceIndex,
			id, sealed.RawName, sealed.Data, sealed.GroupKey, sealed.EndDate,
		)
		if err != nil {
			return nil, fmt.Errorf("fact %d: insert: %w", i, err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// InsertLinks appends links. It never updates existing rows. A rationale is
// stored only encrypted under the record's keys, bound to the link ID.
func (s *PostgresFactStore) InsertLinks(ctx context.Context, tx db.Tx, tenantID, patientID string, links []NewLink) error {
	for i, l := range links {
		origin := l.Origin
		if origin == "" {
			origin = "extraction"
		}
		// The ID is chosen here so the ciphertext can be bound to it
		id := l.LinkID
		if id == "" {
			id = uuid.NewString()
		}
		var rationale []byte
		if l.Rationale != "" {
			if s.sealer == nil {
				return fmt.Errorf("link %d: no keys to seal its rationale with", i)
			}
			var err error
			if rationale, err = SealRationale(ctx, s.sealer, tenantID, id, l.Rationale); err != nil {
				return fmt.Errorf("link %d: %w", i, err)
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO fact_link (link_id, tenant_id, patient_id, source_fact_id, target_fact_id, link_type, rationale_enc,
			                       confidence, origin, source_id, ontology_version, recorded_by, retracts_link_id)
			VALUES ($13::uuid, $1, $2, $3, $4, $5, $6, $7, $8,
			        NULLIF($9, '')::uuid, NULLIF($10, ''), NULLIF($11, ''), NULLIF($12, '')::uuid)`,
			tenantID, patientID, l.SourceFactID, l.TargetFactID, l.Type, rationale,
			l.Confidence, origin, l.SourceID, l.OntologyVersion, l.RecordedBy, l.RetractsLinkID, id)
		if err != nil {
			return fmt.Errorf("link %d: insert: %w", i, err)
		}
	}
	return nil
}

// LinksFor returns effective links touching any of factIDs
func (s *PostgresFactStore) LinksFor(ctx context.Context, tenantID, patientID string, factIDs []string) ([]StoredLink, error) {
	links := []StoredLink{}
	if len(factIDs) == 0 {
		return links, nil
	}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT link_id, source_fact_id, target_fact_id, link_type, rationale_enc, confidence, origin,
			       COALESCE(source_id::text, ''), COALESCE(recorded_by, ''), created_at
			FROM v_effective_links
			WHERE tenant_id = $1 AND patient_id = $2
			  AND (source_fact_id::text = ANY($3) OR target_fact_id::text = ANY($3))
			ORDER BY created_at`, tenantID, patientID, factIDs)
		if err != nil {
			return fmt.Errorf("query links: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var l StoredLink
			var rationale []byte
			if err := rows.Scan(&l.LinkID, &l.SourceFactID, &l.TargetFactID, &l.Type, &rationale, &l.Confidence,
				&l.Origin, &l.SourceID, &l.RecordedBy, &l.CreatedAt); err != nil {
				return fmt.Errorf("scan link: %w", err)
			}
			if len(rationale) > 0 {
				if s.sealer == nil {
					return errors.New("read links: no keys to open them with")
				}
				plain, err := s.sealer.Open(ctx, tenantID, purposeFact, RationaleRecord(l.LinkID), rationale)
				if err != nil {
					return fmt.Errorf("open link %s: %w", l.LinkID, err)
				}
				l.Rationale = string(plain)
			}
			links = append(links, l)
		}
		return rows.Err()
	})
	return links, err
}

// RawLink is a fact_link row as stored (endpoints not resolved)
type RawLink struct {
	LinkID       string
	SourceFactID string
	TargetFactID string
	Type         string
	Confidence   float64
	Retracted    bool
	IsRetraction bool
}

// GetLink reads one stored link for the patient
func (s *PostgresFactStore) GetLink(ctx context.Context, tenantID, patientID, linkID string) (*RawLink, error) {
	var l RawLink
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT l.link_id, l.source_fact_id, l.target_fact_id, l.link_type, l.confidence,
			       EXISTS (SELECT 1 FROM fact_link r WHERE r.retracts_link_id = l.link_id),
			       l.retracts_link_id IS NOT NULL
			FROM fact_link l WHERE l.tenant_id = $1 AND l.patient_id = $2 AND l.link_id::text = $3`,
			tenantID, patientID, linkID,
		).Scan(&l.LinkID, &l.SourceFactID, &l.TargetFactID, &l.Type, &l.Confidence, &l.Retracted, &l.IsRetraction)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get link: %w", err)
	}
	return &l, nil
}

// IsSuperseded reports whether a later fact corrects factID
func (s *PostgresFactStore) IsSuperseded(ctx context.Context, tenantID, factID string) (bool, error) {
	var superseded bool
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM patient_fact WHERE tenant_id = $1 AND supersedes_fact_id::text = $2)`,
			tenantID, factID).Scan(&superseded)
	})
	if err != nil {
		return false, fmt.Errorf("check supersession: %w", err)
	}
	return superseded, nil
}

// FactsByID returns the given facts for the patient
func (s *PostgresFactStore) FactsByID(ctx context.Context, tenantID, patientID string, factIDs []string) ([]StoredFact, error) {
	if len(factIDs) == 0 {
		return []StoredFact{}, nil
	}
	var facts []StoredFact
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+factColumns+` FROM patient_fact
			WHERE tenant_id = $1 AND patient_id = $2 AND fact_id::text = ANY($3) ORDER BY ts`,
			tenantID, patientID, factIDs)
		if err != nil {
			return fmt.Errorf("query facts by id: %w", err)
		}
		facts, err = scanFacts(rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return facts, s.open(ctx, tenantID, facts)
}

// QueryFacts returns facts matching q
func (s *PostgresFactStore) QueryFacts(ctx context.Context, q FactQuery) ([]StoredFact, int, error) {
	if q.TenantID == "" || q.PatientID == "" {
		return nil, 0, fmt.Errorf("tenant and patient are required")
	}
	order, ok := factOrders[q.OrderBy]
	if !ok {
		return nil, 0, fmt.Errorf("invalid order_by %q", q.OrderBy)
	}
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	from := "v_effective_facts"
	if q.IncludeSuperseded {
		from = "patient_fact"
	}
	where := []string{"tenant_id = $1", "patient_id = $2", "confidence >= $3"}
	args := []interface{}{q.TenantID, q.PatientID, q.MinConfidence}
	add := func(clause string, arg interface{}) {
		args = append(args, arg)
		where = append(where, strings.ReplaceAll(clause, "?", fmt.Sprintf("$%d", len(args))))
	}
	if q.SourceID != "" {
		add("source_id::text = ?", q.SourceID)
	}
	if len(q.FactTypes) > 0 {
		add("fact_type = ANY(?)", q.FactTypes)
	}
	if len(q.TagsAny) > 0 {
		add("tags && ?", q.TagsAny)
	}
	for _, group := range q.TagsAllGroups {
		if len(group) > 0 {
			add("tags && ?", group)
		}
	}
	if len(q.TagsExclude) > 0 {
		add("NOT (tags && ?)", q.TagsExclude)
	}
	if q.Start != nil {
		add("ts >= ?", *q.Start)
	}
	if q.End != nil {
		add("ts <= ?", *q.End)
	}
	if q.ExcludeHistorical {
		where = append(where, "NOT (tags && ARRAY['TEMP_PAST', 'ASSERT_HISTORY_OF'])")
	}
	if len(q.Assertions) > 0 {
		add("assertion = ANY(?)", q.Assertions)
	} else if !q.IncludeNegated {
		where = append(where, "assertion <> 'absent'")
	}
	if q.NeedsReviewOnly {
		// Flagged facts a person has not confirmed since
		where = append(where, "needs_review AND coalesce((SELECT r.decision FROM fact_review r WHERE r.tenant_id = "+from+
			".tenant_id AND r.fact_id = "+from+".fact_id ORDER BY r.reviewed_at DESC, r.id DESC LIMIT 1), '') <> 'confirmed'")
	}
	clause := strings.Join(where, " AND ")

	var facts []StoredFact
	total := 0
	err := s.db.WithTenant(ctx, q.TenantID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+from+" WHERE "+clause, args...).Scan(&total); err != nil {
			return fmt.Errorf("count facts: %w", err)
		}
		pageArgs := append(append([]interface{}{}, args...), limit, q.Offset)
		query := fmt.Sprintf("SELECT %s FROM %s WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d",
			factColumns, from, clause, order, len(args)+1, len(args)+2)
		rows, err := tx.Query(ctx, query, pageArgs...)
		if err != nil {
			return fmt.Errorf("query facts: %w", err)
		}
		if facts, err = scanFacts(rows); err != nil {
			return err
		}
		return attachReviews(ctx, tx, q.TenantID, facts)
	})
	if err != nil {
		return nil, 0, err
	}
	return facts, total, s.open(ctx, q.TenantID, facts)
}

// CurrentMedications reads v_current_medications
func (s *PostgresFactStore) CurrentMedications(ctx context.Context, tenantID, patientID string) ([]StoredFact, error) {
	return s.readView(ctx, "v_current_medications", tenantID, patientID)
}

// ActiveConditions reads v_active_conditions
func (s *PostgresFactStore) ActiveConditions(ctx context.Context, tenantID, patientID string) ([]StoredFact, error) {
	return s.readView(ctx, "v_active_conditions", tenantID, patientID)
}

// Allergies reads v_allergies
func (s *PostgresFactStore) Allergies(ctx context.Context, tenantID, patientID string) ([]StoredFact, error) {
	return s.readView(ctx, "v_allergies", tenantID, patientID)
}

func (s *PostgresFactStore) readView(ctx context.Context, view, tenantID, patientID string) ([]StoredFact, error) {
	var facts []StoredFact
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+factColumns+" FROM "+view+
			" WHERE tenant_id = $1 AND patient_id = $2 ORDER BY ts DESC", tenantID, patientID)
		if err != nil {
			return fmt.Errorf("query %s: %w", view, err)
		}
		if facts, err = scanFacts(rows); err != nil {
			return err
		}
		return attachReviews(ctx, tx, tenantID, facts)
	})
	if err != nil {
		return nil, err
	}
	return facts, s.open(ctx, tenantID, facts)
}

// open decrypts facts' wording and details after the read transaction has
// closed, so fetching a key never waits on a second connection inside it
func (s *PostgresFactStore) open(ctx context.Context, tenantID string, facts []StoredFact) error {
	if len(facts) > 0 && s.sealer == nil {
		return errors.New("read facts: no keys to open them with")
	}
	for i := range facts {
		f := &facts[i]
		raw, err := s.sealer.Open(ctx, tenantID, purposeFact, f.FactID+":raw_name", f.rawNameEnc)
		if err != nil {
			return fmt.Errorf("open fact %s: %w", f.FactID, err)
		}
		data, err := s.sealer.Open(ctx, tenantID, purposeFact, f.FactID+":data", f.dataEnc)
		if err != nil {
			return fmt.Errorf("open fact %s: %w", f.FactID, err)
		}
		f.RawName = string(raw)
		if err := json.Unmarshal(data, &f.Data); err != nil {
			return fmt.Errorf("decode fact %s data: %w", f.FactID, err)
		}
		f.rawNameEnc, f.dataEnc = nil, nil
	}
	return nil
}

var typeMap = pgtype.NewMap()

func scanFacts(rows *sql.Rows) ([]StoredFact, error) {
	defer rows.Close()
	facts := []StoredFact{}
	for rows.Next() {
		var f StoredFact
		var codes []byte
		var value, normalized sql.NullFloat64
		var unit, normUnit, analyte string
		if err := rows.Scan(&f.FactID, &f.PatientID, &f.SourceID, &f.TS, &f.FactType, &f.rawNameEnc, &f.dataEnc,
			typeMap.SQLScanner(&f.Tags), &f.Confidence, &codes, &f.SupersedesFactID, &f.CreatedAt,
			&f.Assertion, &f.Subject, &f.Status, &f.TSSource, &value, &unit, &normalized, &normUnit, &analyte,
			&f.NeedsReview, typeMap.SQLScanner(&f.ReviewReasons), &f.LocalID); err != nil {
			return nil, fmt.Errorf("scan fact: %w", err)
		}
		if value.Valid {
			f.Quantity = &Quantity{Value: &value.Float64, Unit: unit, Analyte: analyte}
			if normalized.Valid {
				f.Quantity.Normalized, f.Quantity.NormUnit = &normalized.Float64, normUnit
			}
		}
		if err := json.Unmarshal(codes, &f.ExternalCodes); err != nil {
			return nil, fmt.Errorf("decode external codes: %w", err)
		}
		facts = append(facts, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate facts: %w", err)
	}
	return facts, nil
}

func nonNilData(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return map[string]interface{}{}
	}
	return m
}

// attachReviews sets each fact's latest review decision
func attachReviews(ctx context.Context, tx db.Tx, tenantID string, facts []StoredFact) error {
	if len(facts) == 0 {
		return nil
	}
	ids := make([]string, len(facts))
	for i, f := range facts {
		ids[i] = f.FactID
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (fact_id) fact_id::text, decision FROM fact_review
		WHERE tenant_id = $1 AND fact_id::text = ANY($2) ORDER BY fact_id, reviewed_at DESC, id DESC`, tenantID, ids)
	if err != nil {
		return fmt.Errorf("read reviews: %w", err)
	}
	defer rows.Close()
	latest := map[string]string{}
	for rows.Next() {
		var id, decision string
		if err := rows.Scan(&id, &decision); err != nil {
			return err
		}
		latest[id] = decision
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range facts {
		facts[i].Review = latest[facts[i].FactID]
	}
	return nil
}
