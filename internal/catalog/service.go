// Package catalog administra la parametrización del consultorio que no es
// específica del paciente: por ahora, la activación de especialidades.
//
// Activar una especialidad es un cambio de datos, no de código: el asistente de
// primer arranque y la pantalla de parametrización encienden odontología o
// medicina según el perfil del consultorio.
package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// ErrSpecialtyNotFound indica que no existe una especialidad con ese código.
var ErrSpecialtyNotFound = errors.New("la especialidad no existe")

// ErrSpecialtyExists indica que ya hay una especialidad con ese código.
var ErrSpecialtyExists = errors.New("ya existe una especialidad con ese código")

// ErrInvalidSpecialty indica que el código o el nombre no sirven.
var ErrInvalidSpecialty = errors.New("la especialidad no es válida")

// Specialty es una especialidad del consultorio, activable por instalación.
type Specialty struct {
	Code      string
	Label     string
	Enabled   bool
	UpdatedAt time.Time
}

// Service administra la parametrización del consultorio.
type Service struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewService construye el servicio sobre la base indicada.
func NewService(db *sql.DB, auditor permissions.Auditor) *Service {
	return &Service{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

// List devuelve todas las especialidades, activas e inactivas.
func (s *Service) List(ctx context.Context) ([]Specialty, error) {
	return s.query(ctx, "SELECT code, label, enabled, updated_at FROM specialties ORDER BY code")
}

// Enabled devuelve solo las especialidades activas.
func (s *Service) Enabled(ctx context.Context) ([]Specialty, error) {
	return s.query(ctx, "SELECT code, label, enabled, updated_at FROM specialties WHERE enabled = 1 ORDER BY code")
}

// SetEnabled activa o desactiva una especialidad y lo registra en la bitácora.
func (s *Service) SetEnabled(ctx context.Context, actorID int64, code string, enabled bool) (Specialty, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return Specialty{}, fmt.Errorf("%w: falta el código", ErrSpecialtyNotFound)
	}

	before, err := s.byCode(ctx, code)
	if err != nil {
		return Specialty{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Specialty{}, fmt.Errorf("iniciar la transacción de la especialidad: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE specialties SET enabled = ?, updated_at = ? WHERE code = ?",
		boolToInt(enabled), now.Format(time.RFC3339Nano), code); err != nil {
		return Specialty{}, fmt.Errorf("cambiar el estado de la especialidad: %w", err)
	}

	after := before
	after.Enabled = enabled
	after.UpdatedAt = now

	action := "specialty.enable"
	if !enabled {
		action = "specialty.disable"
	}
	if err := s.audit(ctx, tx, actorID, action, before, after); err != nil {
		return Specialty{}, err
	}
	if err := tx.Commit(); err != nil {
		return Specialty{}, fmt.Errorf("confirmar el estado de la especialidad: %w", err)
	}
	return after, nil
}

// Create agrega una especialidad propia del consultorio y la deja usable: entra
// habilitada y con una copia de la plantilla general de atención.
//
// Una especialidad sin plantilla no puede documentar una atención, así que la
// especialidad y sus secciones entran en la misma transacción: o queda usable o
// no queda nada.
func (s *Service) Create(ctx context.Context, actorID int64, code, label string) (Specialty, error) {
	code = normalizeSpecialtyCode(code)
	label = strings.TrimSpace(label)

	switch {
	case code == "":
		return Specialty{}, fmt.Errorf("%w: falta el código", ErrInvalidSpecialty)
	case !specialtyCodePattern.MatchString(code):
		return Specialty{}, fmt.Errorf("%w: el código admite minúsculas, números y guion bajo, y empieza con una letra", ErrInvalidSpecialty)
	case label == "":
		return Specialty{}, fmt.Errorf("%w: falta el nombre", ErrInvalidSpecialty)
	case len([]rune(label)) > 60:
		return Specialty{}, fmt.Errorf("%w: el nombre supera los 60 caracteres", ErrInvalidSpecialty)
	}

	if _, err := s.byCode(ctx, code); err == nil {
		return Specialty{}, fmt.Errorf("%w: %s", ErrSpecialtyExists, code)
	} else if !errors.Is(err, ErrSpecialtyNotFound) {
		return Specialty{}, err
	}

	now := s.now()
	stamp := now.Format(time.RFC3339Nano)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Specialty{}, fmt.Errorf("iniciar la transacción de la especialidad: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO specialties (code, label, enabled, updated_at) VALUES (?, ?, 1, ?)",
		code, label, stamp); err != nil {
		return Specialty{}, fmt.Errorf("crear la especialidad: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO encounter_templates (specialty_code, name, enabled, created_at, updated_at) VALUES (?, ?, 1, ?, ?)",
		code, label, stamp, stamp); err != nil {
		return Specialty{}, fmt.Errorf("crear la plantilla de la especialidad: %w", err)
	}

	// La base es la plantilla general (medicina). Copiarla deja la atención
	// funcionando desde el primer día; después el consultorio ajusta secciones.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
		 SELECT (SELECT id FROM encounter_templates WHERE specialty_code = ?), key, label, field_type, options, position, required
		 FROM encounter_template_fields
		 WHERE template_id = (SELECT id FROM encounter_templates WHERE specialty_code = 'medicine')
		 ORDER BY position`, code); err != nil {
		return Specialty{}, fmt.Errorf("copiar la plantilla general: %w", err)
	}

	created := Specialty{Code: code, Label: label, Enabled: true, UpdatedAt: now}
	if err := s.audit(ctx, tx, actorID, "specialty.create", Specialty{}, created); err != nil {
		return Specialty{}, err
	}
	if err := tx.Commit(); err != nil {
		return Specialty{}, fmt.Errorf("confirmar la especialidad: %w", err)
	}
	return created, nil
}

func (s *Service) byCode(ctx context.Context, code string) (Specialty, error) {
	var (
		sp        Specialty
		enabled   int
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT code, label, enabled, updated_at FROM specialties WHERE code = ?", code).
		Scan(&sp.Code, &sp.Label, &enabled, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Specialty{}, ErrSpecialtyNotFound
	}
	if err != nil {
		return Specialty{}, fmt.Errorf("leer la especialidad: %w", err)
	}
	sp.Enabled = enabled == 1
	if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		sp.UpdatedAt = t
	}
	return sp, nil
}

func (s *Service) query(ctx context.Context, query string) ([]Specialty, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("consultar las especialidades: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Specialty
	for rows.Next() {
		var (
			sp        Specialty
			enabled   int
			updatedAt string
		)
		if err := rows.Scan(&sp.Code, &sp.Label, &enabled, &updatedAt); err != nil {
			return nil, fmt.Errorf("leer una especialidad: %w", err)
		}
		sp.Enabled = enabled == 1
		if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
			sp.UpdatedAt = t
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// audit registra el cambio dentro de la transacción del llamador.
func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, before, after Specialty) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "specialty",
		EntityID:   after.Code,
		BeforeHash: audit.HashState(specialtyState(before)),
		AfterHash:  audit.HashState(specialtyState(after)),
		Details:    fmt.Sprintf(`{"code":%q,"enabled":%t}`, after.Code, after.Enabled),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la especialidad: %w", err)
	}
	return nil
}

func specialtyState(sp Specialty) map[string]any {
	return map[string]any{"code": sp.Code, "label": sp.Label, "enabled": sp.Enabled}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// specialtyCodePattern: el código viaja en rutas y en la plantilla, así que se
// limita a minúsculas, números y guion bajo, empezando con una letra.
var specialtyCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

func normalizeSpecialtyCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}
