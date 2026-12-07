package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// El PIN es una comodidad de los puestos compartidos: permite cambiar de usuario
// sin volver a escribir la contraseña completa. No reemplaza la contraseña ni
// autoriza nada por sí solo. Se guarda con el mismo argon2id que ella y nunca en
// claro; tampoco aparece en la auditoría.
const (
	minPINLength = 4
	maxPINLength = 8
)

// PINUser es la vista mínima para la pantalla de cambio rápido.
type PINUser struct {
	ID       int64
	FullName string
	Username string
}

// SetPIN define o reemplaza el PIN de una cuenta. actorID es quien lo hace: la
// propia persona o un administrador que lo restablece.
func (s *UserService) SetPIN(ctx context.Context, actorID, userID int64, pin PersonCredential) error {
	if !validPIN(pin) {
		return fmt.Errorf("%w: el PIN debe tener entre %d y %d dígitos", ErrInvalidInput, minPINLength, maxPINLength)
	}

	user, err := s.ByID(ctx, userID)
	if err != nil {
		return err
	}

	hash, err := HashPassword(pin)
	if err != nil {
		return err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción del PIN: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET pin_hash = ?, updated_at = ? WHERE id = ?",
		hash, now.Format(time.RFC3339Nano), userID); err != nil {
		return fmt.Errorf("guardar el PIN: %w", err)
	}
	if err := s.auditPIN(ctx, tx, actorID, user); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar el cambio de PIN: %w", err)
	}
	return nil
}

// VerifyPIN comprueba el PIN de una cuenta. Si la cuenta no tiene PIN, devuelve
// falso sin error: la pantalla simplemente no ofrece el cambio rápido.
func (s *UserService) VerifyPIN(ctx context.Context, userID int64, pin PersonCredential) (bool, error) {
	if !validPIN(pin) {
		return false, nil
	}

	var stored sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT pin_hash FROM users WHERE id = ?", userID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("leer el PIN: %w", err)
	}
	if !stored.Valid || stored.String == "" {
		return false, nil
	}

	ok, err := VerifyPassword(pin, stored.String)
	if err != nil {
		return false, nil
	}
	return ok, nil
}

// UsersWithPIN devuelve las cuentas activas que configuraron un PIN, para la
// pantalla de cambio rápido de usuario.
func (s *UserService) UsersWithPIN(ctx context.Context) ([]PINUser, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, full_name, username FROM users
		 WHERE disabled_at IS NULL AND pin_hash IS NOT NULL
		 ORDER BY full_name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("listar las cuentas con PIN: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PINUser
	for rows.Next() {
		var u PINUser
		if err := rows.Scan(&u.ID, &u.FullName, &u.Username); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// auditPIN registra el cambio sin incluir el PIN ni su hash.
func (s *UserService) auditPIN(ctx context.Context, tx *sql.Tx, actorID int64, user User) error {
	if s.auditor == nil {
		return nil
	}
	state := map[string]any{"user_id": user.ID, "pin_set": true}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "user.pin_set",
		EntityType: "user",
		EntityID:   fmt.Sprintf("%d", user.ID),
		AfterHash:  audit.HashState(state),
		Details:    fmt.Sprintf(`{"user_id":%d,"pin_set":true}`, user.ID),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del PIN: %w", err)
	}
	return nil
}

// validPIN exige entre cuatro y ocho dígitos.
func validPIN(pin PersonCredential) bool {
	digits := []rune(string(pin))
	if len(digits) < minPINLength || len(digits) > maxPINLength {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
