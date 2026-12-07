package patients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Errores de las alergias.
var (
	// ErrAllergyNotFound indica que no existe la alergia indicada.
	ErrAllergyNotFound = errors.New("la alergia no existe")
	// ErrInvalidAllergy indica datos de alergia inválidos.
	ErrInvalidAllergy = errors.New("datos de alergia inválidos")
	// ErrAlreadyResolved indica que la alergia ya estaba resuelta.
	ErrAlreadyResolved = errors.New("la alergia ya estaba resuelta")
)

// Allergy es una alergia registrada del paciente.
//
// Es parte de la historia clínica: una vez registrada es inmutable. Solo puede
// resolverse, y la resolución queda en un registro aparte.
type Allergy struct {
	ID            int64
	PatientID     int64
	Substance     string
	Reaction      string
	Notes         string
	RegisteredBy  int64
	CreatedAt     time.Time
	ResolvedAt    time.Time
	ResolveReason string
}

// Resolved informa si la alergia fue resuelta.
func (a Allergy) Resolved() bool { return !a.ResolvedAt.IsZero() }

// AllergyResolution es el registro inmutable de la resolución de una alergia.
type AllergyResolution struct {
	ID         int64
	AllergyID  int64
	PatientID  int64
	Reason     string
	ResolvedBy int64
	ResolvedAt time.Time
}

// AllergyInput reúne los datos para registrar una alergia.
type AllergyInput struct {
	PatientID int64
	Substance string
	Reaction  string
	Notes     string
}

const allergyColumns = `a.id, a.patient_id, a.substance, a.reaction, a.notes,
	a.registered_by, a.created_at, r.resolved_at, r.reason`

// RecordAllergy registra una alergia del paciente. Queda inmutable: no se edita
// ni se borra; para dejar de considerarla vigente se resuelve.
func (s *Service) RecordAllergy(ctx context.Context, actorID int64, in AllergyInput) (Allergy, error) {
	substance := strings.TrimSpace(in.Substance)
	if substance == "" {
		return Allergy{}, fmt.Errorf("%w: la sustancia es obligatoria", ErrInvalidAllergy)
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return Allergy{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Allergy{}, fmt.Errorf("iniciar la transacción de la alergia: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_allergies (patient_id, substance, reaction, notes, registered_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		in.PatientID, substance, strings.TrimSpace(in.Reaction), strings.TrimSpace(in.Notes), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return Allergy{}, fmt.Errorf("registrar la alergia: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Allergy{}, fmt.Errorf("obtener el id de la alergia: %w", err)
	}

	allergy := Allergy{
		ID: id, PatientID: in.PatientID, Substance: substance,
		Reaction: strings.TrimSpace(in.Reaction), Notes: strings.TrimSpace(in.Notes),
		RegisteredBy: actorID, CreatedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.allergy.record", "patient_allergy", id, "", allergyState(allergy)); err != nil {
		return Allergy{}, err
	}
	if err := tx.Commit(); err != nil {
		return Allergy{}, fmt.Errorf("confirmar la alergia: %w", err)
	}
	return allergy, nil
}

// ResolveAllergy deja de considerar vigente una alergia sin borrarla: la fila
// original queda intacta y la resolución se registra aparte.
func (s *Service) ResolveAllergy(ctx context.Context, actorID, allergyID int64, reason string) (AllergyResolution, error) {
	allergy, err := s.allergy(ctx, allergyID)
	if err != nil {
		return AllergyResolution{}, err
	}
	if allergy.Resolved() {
		return AllergyResolution{}, ErrAlreadyResolved
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AllergyResolution{}, fmt.Errorf("iniciar la transacción de resolución: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_allergy_resolutions (allergy_id, patient_id, reason, resolved_by, resolved_at)
		 VALUES (?, ?, ?, ?, ?)`,
		allergyID, allergy.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return AllergyResolution{}, ErrAlreadyResolved
		}
		return AllergyResolution{}, fmt.Errorf("registrar la resolución: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return AllergyResolution{}, fmt.Errorf("obtener el id de la resolución: %w", err)
	}

	resolution := AllergyResolution{
		ID: id, AllergyID: allergyID, PatientID: allergy.PatientID,
		Reason: strings.TrimSpace(reason), ResolvedBy: actorID, ResolvedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.allergy.resolve", "patient_allergy", allergyID, allergyState(allergy), allergyResState(resolution)); err != nil {
		return AllergyResolution{}, err
	}
	if err := tx.Commit(); err != nil {
		return AllergyResolution{}, fmt.Errorf("confirmar la resolución: %w", err)
	}
	return resolution, nil
}

// AllergiesForPatient devuelve el historial completo de alergias del paciente,
// vigentes y resueltas.
func (s *Service) AllergiesForPatient(ctx context.Context, patientID int64) ([]Allergy, error) {
	query := "SELECT " + allergyColumns + `
		FROM patient_allergies a
		LEFT JOIN patient_allergy_resolutions r ON r.allergy_id = a.id
		WHERE a.patient_id = ?
		ORDER BY a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las alergias: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Allergy
	for rows.Next() {
		allergy, err := scanAllergy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, allergy)
	}
	return out, rows.Err()
}

// CurrentAllergies devuelve las alergias vigentes del paciente. Una alergia
// resuelta no cuenta como vigente.
func (s *Service) CurrentAllergies(ctx context.Context, patientID int64) ([]Allergy, error) {
	query := "SELECT " + allergyColumns + `
		FROM patient_allergies a
		LEFT JOIN patient_allergy_resolutions r ON r.allergy_id = a.id
		WHERE a.patient_id = ? AND r.id IS NULL
		ORDER BY a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las alergias vigentes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Allergy
	for rows.Next() {
		allergy, err := scanAllergy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, allergy)
	}
	return out, rows.Err()
}

func (s *Service) allergy(ctx context.Context, id int64) (Allergy, error) {
	query := "SELECT " + allergyColumns + `
		FROM patient_allergies a
		LEFT JOIN patient_allergy_resolutions r ON r.allergy_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return Allergy{}, fmt.Errorf("consultar la alergia: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Allergy{}, err
		}
		return Allergy{}, ErrAllergyNotFound
	}
	return scanAllergy(rows)
}

func scanAllergy(row interface{ Scan(dest ...any) error }) (Allergy, error) {
	var (
		allergy       Allergy
		createdAt     string
		resolvedAt    sql.NullString
		resolveReason sql.NullString
	)
	if err := row.Scan(&allergy.ID, &allergy.PatientID, &allergy.Substance, &allergy.Reaction, &allergy.Notes,
		&allergy.RegisteredBy, &createdAt, &resolvedAt, &resolveReason); err != nil {
		return Allergy{}, fmt.Errorf("leer una alergia: %w", err)
	}
	allergy.CreatedAt = parseTime(createdAt)
	if resolvedAt.Valid {
		allergy.ResolvedAt = parseTime(resolvedAt.String)
	}
	if resolveReason.Valid {
		allergy.ResolveReason = resolveReason.String
	}
	return allergy, nil
}

func allergyState(a Allergy) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"substance":%q,"reaction":%q,"registered_by":%d}`,
		a.ID, a.PatientID, a.Substance, a.Reaction, a.RegisteredBy)
}

func allergyResState(r AllergyResolution) string {
	return fmt.Sprintf(`{"allergy_id":%d,"patient_id":%d,"resolved_by":%d}`, r.AllergyID, r.PatientID, r.ResolvedBy)
}
