package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// SpecialtiesForUser devuelve los códigos de especialidad asignados a una
// cuenta, en orden alfabético. Una lista vacía significa que la cuenta no es
// profesional: no se ofrece para agendar citas.
func (s *Service) SpecialtiesForUser(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT specialty_code FROM user_specialties WHERE user_id = ? ORDER BY specialty_code", userID)
	if err != nil {
		return nil, fmt.Errorf("listar las especialidades de la cuenta: %w", err)
	}
	defer func() { _ = rows.Close() }()

	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("leer una especialidad de la cuenta: %w", err)
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// SpecialtiesByUser devuelve la asignación de todas las cuentas en una sola
// lectura. La pantalla de usuarios la usa para no consultar cuenta por cuenta.
func (s *Service) SpecialtiesByUser(ctx context.Context) (map[int64][]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT user_id, specialty_code FROM user_specialties ORDER BY user_id, specialty_code")
	if err != nil {
		return nil, fmt.Errorf("listar las especialidades por cuenta: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[int64][]string{}
	for rows.Next() {
		var (
			userID int64
			code   string
		)
		if err := rows.Scan(&userID, &code); err != nil {
			return nil, fmt.Errorf("leer una especialidad por cuenta: %w", err)
		}
		out[userID] = append(out[userID], code)
	}
	return out, rows.Err()
}

// SetUserSpecialties reemplaza la asignación completa de una cuenta. El conjunto
// entra entero o no entra: asignar la mitad no tiene sentido operativo y además
// dejaría la agenda en un estado raro.
//
// Se admiten especialidades desactivadas si ya existen: apagar una especialidad
// no debe borrar el trabajo de asignación de quien la ejercía. La interfaz solo
// ofrece las activas para agregar.
func (s *Service) SetUserSpecialties(ctx context.Context, actorID, userID int64, codes []string) ([]string, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE id = ?", userID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("verificar la cuenta: %w", err)
	}
	if exists == 0 {
		return nil, fmt.Errorf("%w: la cuenta %d", ErrSpecialtyNotFound, userID)
	}

	clean, err := s.normalizeCodes(ctx, codes)
	if err != nil {
		return nil, err
	}

	before, err := s.SpecialtiesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("iniciar la transacción de las especialidades: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM user_specialties WHERE user_id = ?", userID); err != nil {
		return nil, fmt.Errorf("reemplazar las especialidades de la cuenta: %w", err)
	}
	for _, code := range clean {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO user_specialties (user_id, specialty_code, created_at) VALUES (?, ?, ?)",
			userID, code, now); err != nil {
			return nil, fmt.Errorf("asignar la especialidad %q: %w", code, err)
		}
	}

	if err := s.auditSpecialties(ctx, tx, actorID, userID, before, clean); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("confirmar las especialidades de la cuenta: %w", err)
	}
	return clean, nil
}

// normalizeCodes limpia, ordena y verifica los códigos pedidos. Un código
// inexistente corta la asignación: es preferible rechazar el conjunto a guardar
// una relación que después no se puede resolver.
func (s *Service) normalizeCodes(ctx context.Context, codes []string) ([]string, error) {
	seen := map[string]bool{}
	clean := make([]string, 0, len(codes))
	for _, raw := range codes {
		code := normalizeSpecialtyCode(raw)
		if code == "" || seen[code] {
			continue
		}
		if _, err := s.byCode(ctx, code); err != nil {
			if errors.Is(err, ErrSpecialtyNotFound) {
				return nil, fmt.Errorf("%w: %q", ErrSpecialtyNotFound, code)
			}
			return nil, err
		}
		seen[code] = true
		clean = append(clean, code)
	}
	sort.Strings(clean)
	return clean, nil
}

func (s *Service) auditSpecialties(ctx context.Context, tx *sql.Tx, actorID, userID int64, before, after []string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "user.specialties",
		EntityType: "user",
		EntityID:   fmt.Sprintf("%d", userID),
		BeforeHash: audit.HashState(map[string]any{"specialties": before}),
		AfterHash:  audit.HashState(map[string]any{"specialties": after}),
		Details:    fmt.Sprintf(`{"before":%s,"after":%s}`, codesJSON(before), codesJSON(after)),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de las especialidades: %w", err)
	}
	return nil
}

// codesJSON arma la lista entre corchetes sin traer el paquete encoding/json para
// una estructura tan chica.
func codesJSON(codes []string) string {
	quoted := make([]string, 0, len(codes))
	for _, code := range codes {
		quoted = append(quoted, fmt.Sprintf("%q", code))
	}
	return "[" + strings.Join(quoted, ",") + "]"
}
