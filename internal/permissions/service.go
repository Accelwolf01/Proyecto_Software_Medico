package permissions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// Auditor recibe los cambios de permisos para que queden en la bitácora. Se
// define como interfaz para no acoplar el modelo de permisos a la implementación
// del registro de auditoría.
//
// RecordTx inserta dentro de una transacción, de modo que el cambio y su rastro
// se confirmen juntos. Importa hacerlo así porque la base admite un solo
// escritor: usar el pool mientras la transacción retiene la conexión bloquearía.
type Auditor interface {
	Record(ctx context.Context, e audit.Entry) error
	RecordTx(ctx context.Context, tx *sql.Tx, e audit.Entry) error
}

var (
	// ErrUnknownPermission indica que la clave no fue declarada por ningún módulo.
	ErrUnknownPermission = errors.New("el permiso no está declarado por ningún módulo")
	// ErrNoOverride indica que no existe una excepción para ese usuario y permiso.
	ErrNoOverride = errors.New("no hay una excepción para ese usuario y permiso")
)

// Override es una excepción individual vigente.
type Override struct {
	UserID     int64
	Permission string
	Effect     Effect
	GrantedBy  int64
	CreatedAt  time.Time
	Reason     string
}

// Service resuelve permisos y administra las excepciones individuales.
type Service struct {
	db       *sql.DB
	registry *Registry
	auditor  Auditor
	now      func() time.Time
}

// NewService construye el servicio de permisos.
func NewService(db *sql.DB, registry *Registry, auditor Auditor) *Service {
	return &Service{db: db, registry: registry, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

// Registry expone el registro de capacidades.
func (s *Service) Registry() *Registry { return s.registry }

// Role es un rol tal como se almacena en datos. Los roles no se comparan por
// nombre en el código; este listado sirve para asignarlos y mostrarlos.
type Role struct {
	ID          int64
	Name        string
	Description string
	IsSystem    bool
	Disabled    bool
}

// ListRoles devuelve los roles, activos y desactivados.
func (s *Service) ListRoles(ctx context.Context) ([]Role, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, name, description, is_system, disabled_at FROM roles ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("listar los roles: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var roles []Role
	for rows.Next() {
		var (
			role       Role
			isSystem   int
			disabledAt sql.NullString
		)
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &isSystem, &disabledAt); err != nil {
			return nil, fmt.Errorf("leer un rol: %w", err)
		}
		role.IsSystem = isSystem == 1
		role.Disabled = disabledAt.Valid
		roles = append(roles, role)
	}
	return roles, rows.Err()
}

// Effective calcula el conjunto de permisos vigentes para el principal. El
// superadministrador posee todos los permisos declarados, incluidos los que se
// agreguen después. Un permiso ausente del conjunto está denegado.
func (s *Service) Effective(ctx context.Context, p Principal) (map[string]bool, error) {
	set := map[string]bool{}

	if p.IsSuperadmin {
		for _, def := range s.registry.All() {
			set[def.Key] = true
		}
		return set, nil
	}

	if p.RoleID != 0 {
		rows, err := s.db.QueryContext(ctx, "SELECT permission FROM role_permissions WHERE role_id = ?", p.RoleID)
		if err != nil {
			return nil, fmt.Errorf("leer los permisos del rol: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var permission string
			if err := rows.Scan(&permission); err != nil {
				return nil, fmt.Errorf("leer un permiso del rol: %w", err)
			}
			set[permission] = true
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("recorrer los permisos del rol: %w", err)
		}
	}

	// Las excepciones individuales se aplican sobre lo que concedió el rol. La
	// denegación explícita quita el permiso aunque el rol lo hubiera concedido.
	rows, err := s.db.QueryContext(ctx, "SELECT permission, effect FROM user_permission_overrides WHERE user_id = ?", p.UserID)
	if err != nil {
		return nil, fmt.Errorf("leer las excepciones del usuario: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var permission, effect string
		if err := rows.Scan(&permission, &effect); err != nil {
			return nil, fmt.Errorf("leer una excepción del usuario: %w", err)
		}
		if Effect(effect) == EffectDeny {
			delete(set, permission)
			continue
		}
		set[permission] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recorrer las excepciones del usuario: %w", err)
	}

	return set, nil
}

// Has informa si el principal posee el permiso indicado. Por defecto deniega.
func (s *Service) Has(ctx context.Context, p Principal, permission string) (bool, error) {
	set, err := s.Effective(ctx, p)
	if err != nil {
		return false, err
	}
	return set[permission], nil
}

// SetOverride concede o deniega un permiso a un usuario. Solo admite claves
// declaradas, registra quién lo hizo y lo deja asentado en la auditoría.
func (s *Service) SetOverride(ctx context.Context, actorID, userID int64, permission string, effect Effect, reason string) error {
	if !s.registry.Has(permission) {
		return fmt.Errorf("%w: %q", ErrUnknownPermission, permission)
	}
	if !effect.Valid() {
		return fmt.Errorf("efecto inválido %q", effect)
	}

	previous, err := s.Override(ctx, userID, permission)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de la excepción: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_permission_overrides (user_id, permission, effect, granted_by, created_at, reason)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (user_id, permission) DO UPDATE SET
		     effect = excluded.effect,
		     granted_by = excluded.granted_by,
		     created_at = excluded.created_at,
		     reason = excluded.reason`,
		userID, permission, string(effect), actorID, s.now().Format(time.RFC3339Nano), reason,
	); err != nil {
		return fmt.Errorf("guardar la excepción: %w", err)
	}

	action := "permission.grant"
	if effect == EffectDeny {
		action = "permission.deny"
	}
	after := Override{UserID: userID, Permission: permission, Effect: effect, GrantedBy: actorID, Reason: reason}
	if err := s.audit(ctx, tx, actorID, action, userID, previous, &after); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeOverride quita la excepción y deja rastro en la auditoría. Tras revocar,
// vuelve a regir lo que conceda el rol.
func (s *Service) RevokeOverride(ctx context.Context, actorID, userID int64, permission string) error {
	previous, err := s.Override(ctx, userID, permission)
	if err != nil {
		return err
	}
	if previous == nil {
		return fmt.Errorf("%w: %q", ErrNoOverride, permission)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de la revocación: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"DELETE FROM user_permission_overrides WHERE user_id = ? AND permission = ?", userID, permission); err != nil {
		return fmt.Errorf("quitar la excepción: %w", err)
	}
	if err := s.audit(ctx, tx, actorID, "permission.revoke", userID, previous, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// Override devuelve la excepción vigente, o nil si no existe.
func (s *Service) Override(ctx context.Context, userID int64, permission string) (*Override, error) {
	var (
		o         Override
		effect    string
		grantedBy sql.NullInt64
		createdAt string
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT user_id, permission, effect, granted_by, created_at, reason FROM user_permission_overrides WHERE user_id = ? AND permission = ?",
		userID, permission).
		Scan(&o.UserID, &o.Permission, &effect, &grantedBy, &createdAt, &o.Reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leer la excepción: %w", err)
	}
	o.Effect = Effect(effect)
	if grantedBy.Valid {
		o.GrantedBy = grantedBy.Int64
	}
	if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		o.CreatedAt = t
	}
	return &o, nil
}

// OverridesForUser lista las excepciones vigentes de un usuario.
func (s *Service) OverridesForUser(ctx context.Context, userID int64) ([]Override, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT user_id, permission, effect, granted_by, created_at, reason FROM user_permission_overrides WHERE user_id = ? ORDER BY permission",
		userID)
	if err != nil {
		return nil, fmt.Errorf("listar las excepciones: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Override
	for rows.Next() {
		var (
			o         Override
			effect    string
			grantedBy sql.NullInt64
			createdAt string
		)
		if err := rows.Scan(&o.UserID, &o.Permission, &effect, &grantedBy, &createdAt, &o.Reason); err != nil {
			return nil, fmt.Errorf("leer una excepción: %w", err)
		}
		o.Effect = Effect(effect)
		if grantedBy.Valid {
			o.GrantedBy = grantedBy.Int64
		}
		if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
			o.CreatedAt = t
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// audit registra el cambio de una excepción dentro de la transacción, de modo
// que el cambio y su rastro se confirmen juntos.
func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, userID int64, previous, current *Override) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "user_permission_override",
		EntityID:   fmt.Sprintf("%d", userID),
		BeforeHash: overrideHash(previous),
		AfterHash:  overrideHash(current),
		Details:    overrideDetails(userID, previous, current),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del cambio de permiso: %w", err)
	}
	return nil
}

func overrideHash(o *Override) string {
	if o == nil {
		return ""
	}
	return audit.HashState(map[string]string{
		"user":       fmt.Sprintf("%d", o.UserID),
		"permission": o.Permission,
		"effect":     string(o.Effect),
	})
}

// overrideDetails describe el cambio sin incluir ningún secreto: solo el
// usuario, el permiso y el efecto resultante.
func overrideDetails(userID int64, previous, current *Override) string {
	if current == nil {
		permission := ""
		if previous != nil {
			permission = previous.Permission
		}
		return fmt.Sprintf(`{"user_id":%d,"permission":%q,"revoked":true}`, userID, permission)
	}
	return fmt.Sprintf(`{"user_id":%d,"permission":%q,"effect":%q}`, userID, current.Permission, string(current.Effect))
}
