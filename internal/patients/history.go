package patients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Categorías de los antecedentes del paciente.
const (
	// HistoryPersonal es un antecedente personal (patológicos, no quirúrgicos).
	HistoryPersonal = "personal"
	// HistoryFamiliar es un antecedente familiar.
	HistoryFamiliar = "familiar"
	// HistorySurgical es un antecedente quirúrgico.
	HistorySurgical = "quirurgico"
	// HistoryMedication es un medicamento habitual del paciente.
	HistoryMedication = "medicacion"
)

// validCategories reúne las categorías admitidas de antecedentes.
var validCategories = map[string]bool{
	HistoryPersonal:   true,
	HistoryFamiliar:   true,
	HistorySurgical:   true,
	HistoryMedication: true,
}

// Errores de los antecedentes.
var (
	// ErrHistoryNotFound indica que no existe el antecedente indicado.
	ErrHistoryNotFound = errors.New("el antecedente no existe")
	// ErrInvalidHistory indica datos de antecedente inválidos.
	ErrInvalidHistory = errors.New("datos de antecedente inválidos")
	// ErrHistoryAlreadyResolved indica que el antecedente ya estaba resuelto.
	ErrHistoryAlreadyResolved = errors.New("el antecedente ya estaba resuelto")
)

// HistoryEntry es un antecedente registrado del paciente. Cubre en una sola
// tabla discriminada los antecedentes personales, familiares y quirúrgicos, y
// su medicación habitual.
//
// Es parte de la historia clínica: una vez registrado es inmutable. Solo puede
// resolverse, y la resolución queda en un registro aparte.
type HistoryEntry struct {
	ID            int64
	PatientID     int64
	Category      string
	Description   string
	Detail        string
	RegisteredBy  int64
	CreatedAt     time.Time
	ResolvedAt    time.Time
	ResolveReason string
}

// Resolved informa si el antecedente fue resuelto.
func (h HistoryEntry) Resolved() bool { return !h.ResolvedAt.IsZero() }

// HistoryResolution es el registro inmutable de la resolución de un antecedente.
type HistoryResolution struct {
	ID         int64
	HistoryID  int64
	PatientID  int64
	Reason     string
	ResolvedBy int64
	ResolvedAt time.Time
}

// HistoryInput reúne los datos para registrar un antecedente. Detail es
// opcional; para la medicación habitual lleva la dosis y la frecuencia.
type HistoryInput struct {
	PatientID   int64
	Category    string
	Description string
	Detail      string
}

const historyColumns = `a.id, a.patient_id, a.category, a.description, a.detail,
	a.registered_by, a.created_at, r.resolved_at, r.reason`

// RecordHistory registra un antecedente del paciente. Queda inmutable: no se
// edita ni se borra; para dejar de considerarlo vigente se resuelve.
func (s *Service) RecordHistory(ctx context.Context, actorID int64, in HistoryInput) (HistoryEntry, error) {
	category := strings.TrimSpace(in.Category)
	if !validCategories[category] {
		return HistoryEntry{}, fmt.Errorf("%w: la categoría %q no es válida", ErrInvalidHistory, category)
	}
	description := strings.TrimSpace(in.Description)
	if description == "" {
		return HistoryEntry{}, fmt.Errorf("%w: la descripción es obligatoria", ErrInvalidHistory)
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return HistoryEntry{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("iniciar la transacción del antecedente: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_history (patient_id, category, description, detail, registered_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		in.PatientID, category, description, strings.TrimSpace(in.Detail), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("registrar el antecedente: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("obtener el id del antecedente: %w", err)
	}

	entry := HistoryEntry{
		ID: id, PatientID: in.PatientID, Category: category,
		Description: description, Detail: strings.TrimSpace(in.Detail),
		RegisteredBy: actorID, CreatedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.history.record", "patient_history", id, "", historyState(entry)); err != nil {
		return HistoryEntry{}, err
	}
	if err := tx.Commit(); err != nil {
		return HistoryEntry{}, fmt.Errorf("confirmar el antecedente: %w", err)
	}
	return entry, nil
}

// ResolveHistory deja de considerar vigente un antecedente sin borrarlo: la
// fila original queda intacta y la resolución se registra aparte.
func (s *Service) ResolveHistory(ctx context.Context, actorID, entryID int64, reason string) (HistoryResolution, error) {
	entry, err := s.history(ctx, entryID)
	if err != nil {
		return HistoryResolution{}, err
	}
	if entry.Resolved() {
		return HistoryResolution{}, ErrHistoryAlreadyResolved
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HistoryResolution{}, fmt.Errorf("iniciar la transacción de resolución: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_history_resolutions (history_id, patient_id, reason, resolved_by, resolved_at)
		 VALUES (?, ?, ?, ?, ?)`,
		entryID, entry.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return HistoryResolution{}, ErrHistoryAlreadyResolved
		}
		return HistoryResolution{}, fmt.Errorf("registrar la resolución: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return HistoryResolution{}, fmt.Errorf("obtener el id de la resolución: %w", err)
	}

	resolution := HistoryResolution{
		ID: id, HistoryID: entryID, PatientID: entry.PatientID,
		Reason: strings.TrimSpace(reason), ResolvedBy: actorID, ResolvedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.history.resolve", "patient_history", entryID, historyState(entry), historyResState(resolution)); err != nil {
		return HistoryResolution{}, err
	}
	if err := tx.Commit(); err != nil {
		return HistoryResolution{}, fmt.Errorf("confirmar la resolución: %w", err)
	}
	return resolution, nil
}

// HistoryForPatient devuelve el historial completo de antecedentes del
// paciente, vigentes y resueltos.
func (s *Service) HistoryForPatient(ctx context.Context, patientID int64) ([]HistoryEntry, error) {
	query := "SELECT " + historyColumns + `
		FROM patient_history a
		LEFT JOIN patient_history_resolutions r ON r.history_id = a.id
		WHERE a.patient_id = ?
		ORDER BY a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar los antecedentes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []HistoryEntry
	for rows.Next() {
		entry, err := scanHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// CurrentHistory devuelve los antecedentes vigentes del paciente. Un
// antecedente resuelto no cuenta como vigente.
func (s *Service) CurrentHistory(ctx context.Context, patientID int64) ([]HistoryEntry, error) {
	query := "SELECT " + historyColumns + `
		FROM patient_history a
		LEFT JOIN patient_history_resolutions r ON r.history_id = a.id
		WHERE a.patient_id = ? AND r.id IS NULL
		ORDER BY a.category, a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar los antecedentes vigentes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []HistoryEntry
	for rows.Next() {
		entry, err := scanHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Service) history(ctx context.Context, id int64) (HistoryEntry, error) {
	query := "SELECT " + historyColumns + `
		FROM patient_history a
		LEFT JOIN patient_history_resolutions r ON r.history_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("consultar el antecedente: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return HistoryEntry{}, err
		}
		return HistoryEntry{}, ErrHistoryNotFound
	}
	return scanHistory(rows)
}

func scanHistory(row interface{ Scan(dest ...any) error }) (HistoryEntry, error) {
	var (
		entry         HistoryEntry
		createdAt     string
		resolvedAt    sql.NullString
		resolveReason sql.NullString
	)
	if err := row.Scan(&entry.ID, &entry.PatientID, &entry.Category, &entry.Description, &entry.Detail,
		&entry.RegisteredBy, &createdAt, &resolvedAt, &resolveReason); err != nil {
		return HistoryEntry{}, fmt.Errorf("leer un antecedente: %w", err)
	}
	entry.CreatedAt = parseTime(createdAt)
	if resolvedAt.Valid {
		entry.ResolvedAt = parseTime(resolvedAt.String)
	}
	if resolveReason.Valid {
		entry.ResolveReason = resolveReason.String
	}
	return entry, nil
}

func historyState(h HistoryEntry) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"category":%q,"description":%q,"registered_by":%d}`,
		h.ID, h.PatientID, h.Category, h.Description, h.RegisteredBy)
}

func historyResState(r HistoryResolution) string {
	return fmt.Sprintf(`{"history_id":%d,"patient_id":%d,"resolved_by":%d}`, r.HistoryID, r.PatientID, r.ResolvedBy)
}
