package clinical

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/no-emr/platform/pkg/db"
)

// ErrPatientLimit is returned when a new patient would exceed what the
// organization may hold: an individual's record holds only its owner
var ErrPatientLimit = errors.New("this record holds one patient")

// sqlstatePatientLimit is raised by the patient_limit_check trigger
const sqlstatePatientLimit = "NE001"

func asPatientLimit(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == sqlstatePatientLimit {
		return ErrPatientLimit
	}
	return err
}

// Identifier kinds accepted by patient_identifier
const (
	IdentifierPhone    = "phone"
	IdentifierEmail    = "email"
	IdentifierMRN      = "mrn"
	IdentifierExternal = "external"
)

// Sealer encrypts identifier values and computes their blind index (implemented by vault.Vault)
type Sealer interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
	BlindIndex(ctx context.Context, tenantID, purpose, value string) (string, error)
}

// purposeIdentifier matches vault.PurposeIdentifier
const purposeIdentifier = "patient_identifier"

// PatientResolver maps channel identifiers to patients, creating patients on first contact.
// With a sealer, identifier values are stored encrypted and looked up by a
// per-tenant blind index: the database holds no readable phone numbers, emails or MRNs.
type PatientResolver struct {
	db     db.DB
	sealer Sealer
}

// NewPatientResolver creates a resolver
func NewPatientResolver(database db.DB) *PatientResolver {
	return &PatientResolver{db: database}
}

// WithSealer stores identifiers encrypted and blind-indexed
func (r *PatientResolver) WithSealer(sealer Sealer) *PatientResolver {
	r.sealer = sealer
	return r
}

// storedIdentifier is how an identifier is written: either the plaintext value
// (no sealer) or a blind index plus ciphertext
type storedIdentifier struct {
	plain string
	hash  interface{}
	enc   []byte
}

func (r *PatientResolver) protect(ctx context.Context, tenantID, kind, value string) (storedIdentifier, error) {
	if r.sealer == nil {
		return storedIdentifier{plain: value}, nil
	}
	hash, err := r.sealer.BlindIndex(ctx, tenantID, purposeIdentifier, IdentifierIndexValue(kind, value))
	if err != nil {
		return storedIdentifier{}, fmt.Errorf("index identifier: %w", err)
	}
	enc, err := r.sealer.Seal(ctx, tenantID, purposeIdentifier, IdentifierRecord(kind, hash), []byte(value))
	if err != nil {
		return storedIdentifier{}, fmt.Errorf("encrypt identifier: %w", err)
	}
	// plain is kept only for matching rows written before encryption (value_hash IS NULL)
	return storedIdentifier{plain: value, hash: hash, enc: enc}, nil
}

// IdentifierIndexValue is the input to an identifier's blind index
func IdentifierIndexValue(kind, normalizedValue string) string { return kind + ":" + normalizedValue }

// IdentifierRecord is the record ID an encrypted identifier value is bound to
func IdentifierRecord(kind, hash string) string { return kind + ":" + hash }

// identifierMatch selects an identifier row by blind index, or by plaintext for
// rows written before encryption ($3 = hash or NULL, $4 = plaintext)
const identifierMatch = `tenant_id = $1 AND kind = $2 AND (value_hash = $3 OR (value_hash IS NULL AND value = $4))`

var errIdentifierRace = errors.New("identifier created concurrently")

// ResolveByIdentifier returns the patient for (tenant, kind, value), creating
// the patient and identifier if none exists.
func (r *PatientResolver) ResolveByIdentifier(ctx context.Context, tenantID, kind, value string) (string, bool, error) {
	value, err := NormalizeIdentifier(kind, value)
	if err != nil {
		return "", false, err
	}
	id, err := r.protect(ctx, tenantID, kind, value)
	if err != nil {
		return "", false, err
	}
	stored := id.plain
	if id.enc != nil {
		stored = ""
	}

	// A concurrent first contact can win the identifier insert; retry once to read its row
	for attempt := 0; attempt < 2; attempt++ {
		var patientID string
		var created bool
		err = r.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
			err := tx.QueryRow(ctx, `
				WITH existing AS (
					SELECT patient_id FROM patient_identifier WHERE `+identifierMatch+` LIMIT 1
				),
				new_patient AS (
					INSERT INTO patient (tenant_id)
					SELECT $1 WHERE NOT EXISTS (SELECT 1 FROM existing)
					RETURNING id
				),
				new_identifier AS (
					INSERT INTO patient_identifier (tenant_id, patient_id, kind, value, value_hash, value_enc)
					SELECT $1, id, $2, NULLIF($5, ''), $3, $6 FROM new_patient
					ON CONFLICT DO NOTHING
					RETURNING patient_id
				)
				SELECT patient_id::text, FALSE FROM existing
				UNION ALL
				SELECT patient_id::text, TRUE FROM new_identifier`,
				tenantID, kind, id.hash, id.plain, stored, id.enc,
			).Scan(&patientID, &created)
			if errors.Is(err, sql.ErrNoRows) {
				return errIdentifierRace
			}
			return err
		})
		if errors.Is(err, errIdentifierRace) {
			continue
		}
		if err != nil {
			return "", false, fmt.Errorf("resolve patient: %w", asPatientLimit(err))
		}
		return patientID, created, nil
	}
	return "", false, fmt.Errorf("resolve patient: %w", errIdentifierRace)
}

// e164 is the stored form of phone identifiers
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// ErrInvalidPhone is returned for phone numbers that are not international (E.164) numbers
var ErrInvalidPhone = errors.New("phone identifier must be an international number with country code (E.164, e.g. +919812345678)")

// NormalizePhone returns phone in E.164 form. Spaces, dashes, dots and
// parentheses are removed and a leading 00 becomes +. A number without + or 00
// is taken to already include its country code, as some messaging channels send them;
// national numbers without a country code cannot be told apart and are not guessed.
func NormalizePhone(phone string) (string, error) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(phone) {
		switch {
		case unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return "", ErrInvalidPhone
		}
	}
	value := b.String()
	switch {
	case strings.HasPrefix(value, "+"):
	case strings.HasPrefix(value, "00"):
		value = "+" + value[2:]
	default:
		value = "+" + value
	}
	if !e164.MatchString(value) {
		return "", ErrInvalidPhone
	}
	return value, nil
}

// NormalizeIdentifier canonicalizes identifier values so lookups are stable
func NormalizeIdentifier(kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch kind {
	case IdentifierPhone:
		phone, err := NormalizePhone(value)
		if err != nil {
			return "", err
		}
		value = phone
	case IdentifierEmail:
		value = strings.ToLower(value)
	case IdentifierMRN, IdentifierExternal:
	default:
		return "", fmt.Errorf("unknown identifier kind %q", kind)
	}
	if value == "" {
		return "", fmt.Errorf("empty %s identifier", kind)
	}
	return value, nil
}

// Exists reports whether patientID belongs to tenantID
func (r *PatientResolver) Exists(ctx context.Context, tenantID, patientID string) (bool, error) {
	var exists bool
	err := r.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM patient WHERE tenant_id = $1 AND id::text = $2)`,
			tenantID, patientID,
		).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("check patient: %w", err)
	}
	return exists, nil
}

// ErrIdentifierOwned is returned when an identifier already belongs to another patient
var ErrIdentifierOwned = errors.New("identifier belongs to another patient")

// AddIdentifier attaches an identifier to a patient; attaching one the patient already has is a no-op
func (r *PatientResolver) AddIdentifier(ctx context.Context, tenantID, patientID, kind, value string) error {
	value, err := NormalizeIdentifier(kind, value)
	if err != nil {
		return err
	}
	id, err := r.protect(ctx, tenantID, kind, value)
	if err != nil {
		return err
	}
	stored := id.plain
	if id.enc != nil {
		stored = ""
	}
	return r.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		var owner string
		err := tx.QueryRow(ctx, `SELECT patient_id::text FROM patient_identifier WHERE `+identifierMatch+` LIMIT 1`,
			tenantID, kind, id.hash, id.plain).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				INSERT INTO patient_identifier (tenant_id, patient_id, kind, value, value_hash, value_enc)
				VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6)
				ON CONFLICT DO NOTHING
				RETURNING patient_id::text`, tenantID, patientID, kind, stored, id.hash, id.enc).Scan(&owner)
			if errors.Is(err, sql.ErrNoRows) {
				// Inserted concurrently: read the winner
				err = tx.QueryRow(ctx, `SELECT patient_id::text FROM patient_identifier WHERE `+identifierMatch+` LIMIT 1`,
					tenantID, kind, id.hash, id.plain).Scan(&owner)
			}
		}
		if err != nil {
			return fmt.Errorf("add identifier: %w", err)
		}
		if owner != patientID {
			return ErrIdentifierOwned
		}
		return nil
	})
}

// SetDemographics records date of birth (YYYY-MM-DD) and sex when given
func (r *PatientResolver) SetDemographics(ctx context.Context, tenantID, patientID, dateOfBirth, sex string) error {
	if dateOfBirth == "" && sex == "" {
		return nil
	}
	return r.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE patient SET date_of_birth = COALESCE(NULLIF($3, '')::date, date_of_birth), sex = COALESCE(NULLIF($4, ''), sex)
			WHERE tenant_id = $1 AND id::text = $2`, tenantID, patientID, dateOfBirth, sex)
		if err != nil {
			return fmt.Errorf("set demographics: %w", err)
		}
		return nil
	})
}

// PatientInfo is a patient as listed: no identifiers, which stay encrypted
type PatientInfo struct {
	PatientID   string    `json:"patient_id"`
	DateOfBirth string    `json:"date_of_birth,omitempty"`
	Sex         string    `json:"sex,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// List returns a tenant's patients, newest first, and the total count
func (r *PatientResolver) List(ctx context.Context, tenantID string, limit, offset int) ([]PatientInfo, int, error) {
	out := []PatientInfo{}
	total := 0
	err := r.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM patient WHERE tenant_id = $1`, tenantID).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, COALESCE(to_char(date_of_birth, 'YYYY-MM-DD'), ''), COALESCE(sex, ''), created_at
			FROM patient WHERE tenant_id = $1 ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`, tenantID, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PatientInfo
			if err := rows.Scan(&p.PatientID, &p.DateOfBirth, &p.Sex, &p.CreatedAt); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list patients: %w", err)
	}
	return out, total, nil
}
