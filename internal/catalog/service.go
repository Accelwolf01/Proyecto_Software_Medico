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
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// ErrSpecialtyNotFound indica que no existe una especialidad con ese código.
var ErrSpecialtyNotFound = errors.New("la especialidad no existe")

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
