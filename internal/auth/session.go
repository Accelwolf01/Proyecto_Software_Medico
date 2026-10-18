package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrSessionInvalid cubre cualquier sesión que no esté vigente: testigo
// desconocido, cerrada o vencida. El mensaje es uniforme a propósito.
var ErrSessionInvalid = errors.New("la sesión no es válida o venció")

// sessionTokenBytes es la longitud del testigo aleatorio que viaja en la cookie.
const sessionTokenBytes = 32

// Session es una sesión del lado del servidor.
type Session struct {
	ID         int64
	UserID     int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
	ClosedAt   time.Time
	LockedAt   time.Time
	RemoteAddr string
}

// Active informa si la sesión sigue vigente en el momento indicado.
func (s Session) Active(now time.Time) bool {
	return s.ClosedAt.IsZero() && now.Before(s.ExpiresAt)
}

// Locked informa si la sesión está bloqueada. Una sesión bloqueada sigue siendo
// válida: sirve para desbloquearse o cambiar de usuario, no para operar.
func (s Session) Locked() bool { return !s.LockedAt.IsZero() }

// SessionService administra las sesiones. El testigo en claro solo se entrega al
// crear la sesión; en la base se guarda su huella.
type SessionService struct {
	db  *sql.DB
	ttl time.Duration
	now func() time.Time
}

// NewSessionService construye el servicio de sesiones con el tiempo de vida
// indicado.
func NewSessionService(db *sql.DB, ttl time.Duration) *SessionService {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &SessionService{db: db, ttl: ttl, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock reemplaza el reloj. Se usa en las pruebas para forzar el vencimiento.
func (s *SessionService) SetClock(now func() time.Time) { s.now = now }

// Create genera una sesión para el usuario y devuelve el testigo en claro que
// debe entregarse al cliente.
func (s *SessionService) Create(ctx context.Context, userID int64, remoteAddr string) (string, Session, error) {
	raw := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("generar el testigo de sesión: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	now := s.now()
	session := Session{
		UserID:     userID,
		CreatedAt:  now,
		ExpiresAt:  now.Add(s.ttl),
		LastSeenAt: now,
		RemoteAddr: remoteAddr,
	}

	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at, remote_addr)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		hashToken(token), userID,
		now.Format(time.RFC3339Nano), session.ExpiresAt.Format(time.RFC3339Nano),
		now.Format(time.RFC3339Nano), remoteAddr)
	if err != nil {
		return "", Session{}, fmt.Errorf("guardar la sesión: %w", err)
	}
	session.ID, _ = res.LastInsertId()
	return token, session, nil
}

// Lookup devuelve la sesión vigente del testigo, o ErrSessionInvalid.
func (s *SessionService) Lookup(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrSessionInvalid
	}

	var (
		session   Session
		createdAt string
		expiresAt string
		lastSeen  string
		closedAt  sql.NullString
		lockedAt  sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, user_id, created_at, expires_at, last_seen_at, closed_at, locked_at, remote_addr
		 FROM sessions WHERE token_hash = ?`, hashToken(token)).
		Scan(&session.ID, &session.UserID, &createdAt, &expiresAt, &lastSeen, &closedAt, &lockedAt, &session.RemoteAddr)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSessionInvalid
	}
	if err != nil {
		return Session{}, fmt.Errorf("leer la sesión: %w", err)
	}

	session.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	session.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expiresAt)
	session.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastSeen)
	if closedAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, closedAt.String); err == nil {
			session.ClosedAt = t
		}
	}
	if lockedAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, lockedAt.String); err == nil {
			session.LockedAt = t
		}
	}

	if !session.Active(s.now()) {
		return Session{}, ErrSessionInvalid
	}
	return session, nil
}

// Touch actualiza la última vez vista de la sesión.
func (s *SessionService) Touch(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx,
		"UPDATE sessions SET last_seen_at = ? WHERE id = ?", s.now().Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("actualizar la sesión: %w", err)
	}
	return nil
}

// Close cierra la sesión. Es idempotente: cerrar una sesión inexistente no falla.
func (s *SessionService) Close(ctx context.Context, token string) error {
	if _, err := s.db.ExecContext(ctx,
		"UPDATE sessions SET closed_at = ? WHERE token_hash = ? AND closed_at IS NULL",
		s.now().Format(time.RFC3339Nano), hashToken(token)); err != nil {
		return fmt.Errorf("cerrar la sesión: %w", err)
	}
	return nil
}

// Lock bloquea la sesión. Una sesión bloqueada sigue siendo válida para
// desbloquearse o cambiar de usuario, pero no para operar.
func (s *SessionService) Lock(ctx context.Context, token string) error {
	if _, err := s.Lookup(ctx, token); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE sessions SET locked_at = ? WHERE token_hash = ? AND closed_at IS NULL",
		s.now().Format(time.RFC3339Nano), hashToken(token))
	if err != nil {
		return fmt.Errorf("bloquear la sesión: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return ErrSessionInvalid
	}
	return nil
}

// Unlock quita el bloqueo de la sesión.
func (s *SessionService) Unlock(ctx context.Context, token string) error {
	if _, err := s.Lookup(ctx, token); err != nil {
		return err
	}
	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx,
		"UPDATE sessions SET locked_at = NULL, last_seen_at = ? WHERE token_hash = ? AND closed_at IS NULL",
		now, hashToken(token))
	if err != nil {
		return fmt.Errorf("desbloquear la sesión: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return ErrSessionInvalid
	}
	return nil
}

// Switch cierra la sesión actual y abre una nueva para otra cuenta, sin pedir la
// contraseña: el PIN ya se verificó antes de llegar aquí. La cuenta destino debe
// existir y estar activa.
func (s *SessionService) Switch(ctx context.Context, oldToken string, targetUserID int64, remoteAddr string) (string, Session, error) {
	if _, err := s.Lookup(ctx, oldToken); err != nil {
		return "", Session{}, err
	}

	var disabled sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT disabled_at FROM users WHERE id = ?", targetUserID).Scan(&disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Session{}, ErrSessionInvalid
	}
	if err != nil {
		return "", Session{}, fmt.Errorf("comprobar la cuenta destino: %w", err)
	}
	if disabled.Valid {
		return "", Session{}, ErrSessionInvalid
	}

	raw := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("generar el testigo de sesión: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	now := s.now()
	session := Session{
		UserID:     targetUserID,
		CreatedAt:  now,
		ExpiresAt:  now.Add(s.ttl),
		LastSeenAt: now,
		RemoteAddr: remoteAddr,
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Session{}, fmt.Errorf("iniciar el cambio de sesión: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE sessions SET closed_at = ? WHERE token_hash = ? AND closed_at IS NULL",
		now.Format(time.RFC3339Nano), hashToken(oldToken)); err != nil {
		return "", Session{}, fmt.Errorf("cerrar la sesión anterior: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at, remote_addr)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		hashToken(token), targetUserID,
		now.Format(time.RFC3339Nano), session.ExpiresAt.Format(time.RFC3339Nano),
		now.Format(time.RFC3339Nano), remoteAddr)
	if err != nil {
		return "", Session{}, fmt.Errorf("guardar la sesión nueva: %w", err)
	}
	session.ID, _ = res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return "", Session{}, fmt.Errorf("confirmar el cambio de sesión: %w", err)
	}
	return token, session, nil
}

// hashToken calcula la huella del testigo que se guarda en la base.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
