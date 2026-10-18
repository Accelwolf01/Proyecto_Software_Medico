package permissions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// CreateRoleInput reúne los datos para crear un rol. Si se indica PresetKey y no
// se envían permisos, el rol nace con los del preset; si se envían permisos,
// esos mandan (partir de la plantilla y ajustar).
type CreateRoleInput struct {
	Name        string
	Description string
	PresetKey   string
	Permissions []string
}

// UpdateRoleInput permite cambiar campos concretos de un rol. Un campo nil no se
// modifica. Un Permissions no nil reemplaza el conjunto completo.
type UpdateRoleInput struct {
	Name        *string
	Description *string
	Permissions []string
}

// RoleDetail es un rol con sus capacidades, como lo consume el editor de roles.
type RoleDetail struct {
	Role
	Permissions []string
}

// Preset busca una plantilla por su clave.
func (s *Service) Preset(key string) (Preset, bool) {
	for _, p := range s.Presets() {
		if p.Key == key {
			return p, true
		}
	}
	return Preset{}, false
}

// ListRolesDetailed devuelve los roles con sus capacidades, para el editor.
func (s *Service) ListRolesDetailed(ctx context.Context) ([]RoleDetail, error) {
	roles, err := s.ListRoles(ctx)
	if err != nil {
		return nil, err
	}

	byRole := map[int64][]string{}
	rows, err := s.db.QueryContext(ctx, "SELECT role_id, permission FROM role_permissions ORDER BY permission")
	if err != nil {
		return nil, fmt.Errorf("listar los permisos de los roles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var roleID int64
		var permission string
		if err := rows.Scan(&roleID, &permission); err != nil {
			return nil, fmt.Errorf("leer un permiso de rol: %w", err)
		}
		byRole[roleID] = append(byRole[roleID], permission)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recorrer los permisos de los roles: %w", err)
	}

	out := make([]RoleDetail, 0, len(roles))
	for _, role := range roles {
		perms := byRole[role.ID]
		if perms == nil {
			perms = []string{}
		}
		out = append(out, RoleDetail{Role: role, Permissions: perms})
	}
	return out, nil
}

// RolePermissions devuelve las capacidades concedidas a un rol, ordenadas.
func (s *Service) RolePermissions(ctx context.Context, roleID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT permission FROM role_permissions WHERE role_id = ? ORDER BY permission", roleID)
	if err != nil {
		return nil, fmt.Errorf("listar los permisos del rol: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []string{}
	for rows.Next() {
		var permission string
		if err := rows.Scan(&permission); err != nil {
			return nil, fmt.Errorf("leer un permiso del rol: %w", err)
		}
		out = append(out, permission)
	}
	return out, rows.Err()
}

// RoleByID busca un rol por su identificador.
func (s *Service) RoleByID(ctx context.Context, roleID int64) (Role, error) {
	var (
		role       Role
		isSystem   int
		disabledAt sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT id, name, description, is_system, disabled_at FROM roles WHERE id = ?", roleID).
		Scan(&role.ID, &role.Name, &role.Description, &isSystem, &disabledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Role{}, ErrRoleNotFound
	}
	if err != nil {
		return Role{}, fmt.Errorf("leer el rol: %w", err)
	}
	role.IsSystem = isSystem == 1
	role.Disabled = disabledAt.Valid
	return role, nil
}

// CreateRole crea un rol a partir de una plantilla y sus ajustes, y lo audita.
// Los roles son datos: nunca se comparan por nombre en el código.
func (s *Service) CreateRole(ctx context.Context, actorID int64, in CreateRoleInput) (Role, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" {
		return Role{}, fmt.Errorf("%w: el nombre del rol es obligatorio", ErrInvalidRole)
	}

	permissions, err := s.resolveRolePermissions(in)
	if err != nil {
		return Role{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Role{}, fmt.Errorf("iniciar la transacción de alta de rol: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO roles (name, description, is_system, created_at, updated_at) VALUES (?, ?, 0, ?, ?)`,
		in.Name, in.Description, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return Role{}, ErrRoleNameTaken
		}
		return Role{}, fmt.Errorf("crear el rol: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Role{}, fmt.Errorf("obtener el id del rol creado: %w", err)
	}
	if err := insertRolePermissions(ctx, tx, id, permissions, now); err != nil {
		return Role{}, err
	}

	role := Role{ID: id, Name: in.Name, Description: in.Description}
	if err := s.auditRole(ctx, tx, actorID, "role.create", nil, roleState(role, permissions)); err != nil {
		return Role{}, err
	}
	if err := tx.Commit(); err != nil {
		return Role{}, fmt.Errorf("confirmar el alta del rol: %w", err)
	}
	return role, nil
}

// UpdateRole cambia el nombre, la descripción o el conjunto de permisos de un
// rol, y lo audita. Un Permissions no nil reemplaza el conjunto completo.
func (s *Service) UpdateRole(ctx context.Context, actorID, roleID int64, in UpdateRoleInput) (Role, error) {
	before, err := s.RoleByID(ctx, roleID)
	if err != nil {
		return Role{}, err
	}
	beforePermissions, err := s.RolePermissions(ctx, roleID)
	if err != nil {
		return Role{}, err
	}

	after := before
	if in.Name != nil {
		after.Name = strings.TrimSpace(*in.Name)
		if after.Name == "" {
			return Role{}, fmt.Errorf("%w: el nombre del rol no puede quedar vacío", ErrInvalidRole)
		}
	}
	if in.Description != nil {
		after.Description = strings.TrimSpace(*in.Description)
	}

	afterPermissions := beforePermissions
	if in.Permissions != nil {
		validated, err := s.validatePermissions(in.Permissions)
		if err != nil {
			return Role{}, err
		}
		afterPermissions = validated
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Role{}, fmt.Errorf("iniciar la transacción de edición de rol: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE roles SET name = ?, description = ?, updated_at = ? WHERE id = ?",
		after.Name, after.Description, now.Format(time.RFC3339Nano), roleID); err != nil {
		if isUniqueViolation(err) {
			return Role{}, ErrRoleNameTaken
		}
		return Role{}, fmt.Errorf("actualizar el rol: %w", err)
	}
	if in.Permissions != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM role_permissions WHERE role_id = ?", roleID); err != nil {
			return Role{}, fmt.Errorf("quitar los permisos anteriores del rol: %w", err)
		}
		if err := insertRolePermissions(ctx, tx, roleID, afterPermissions, now); err != nil {
			return Role{}, err
		}
	}

	if err := s.auditRole(ctx, tx, actorID, "role.update", roleState(before, beforePermissions), roleState(after, afterPermissions)); err != nil {
		return Role{}, err
	}
	if err := tx.Commit(); err != nil {
		return Role{}, fmt.Errorf("confirmar la edición del rol: %w", err)
	}
	return after, nil
}

// resolveRolePermissions decide el conjunto de permisos de un rol nuevo: los
// explícitos si se enviaron, o los de la plantilla indicada.
func (s *Service) resolveRolePermissions(in CreateRoleInput) ([]string, error) {
	if len(in.Permissions) > 0 {
		validated, err := s.validatePermissions(in.Permissions)
		if err != nil {
			return nil, err
		}
		return validated, nil
	}
	if in.PresetKey == "" {
		return []string{}, nil
	}
	preset, ok := s.Preset(in.PresetKey)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownPreset, in.PresetKey)
	}
	validated, err := s.validatePermissions(preset.Permissions)
	if err != nil {
		return nil, err
	}
	return validated, nil
}

// validatePermissions exige que cada clave haya sido declarada y devuelve el
// conjunto sin repetir y ordenado.
func (s *Service) validatePermissions(keys []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if !s.registry.Has(key) {
			return nil, fmt.Errorf("%w: %q", ErrUnknownPermission, key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out, nil
}

// insertRolePermissions escribe las capacidades de un rol dentro de la
// transacción del llamador.
func insertRolePermissions(ctx context.Context, tx *sql.Tx, roleID int64, permissions []string, now time.Time) error {
	for _, permission := range permissions {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO role_permissions (role_id, permission, created_at) VALUES (?, ?, ?)",
			roleID, permission, now.Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("conceder %q al rol: %w", permission, err)
		}
	}
	return nil
}

// auditRole registra un cambio de rol dentro de la transacción. Nunca incluye
// secretos: solo el nombre, la descripción y las capacidades.
func (s *Service) auditRole(ctx context.Context, tx *sql.Tx, actorID int64, action string, before, after map[string]any) error {
	if s.auditor == nil {
		return nil
	}
	beforeHash := ""
	if before != nil {
		beforeHash = audit.HashState(before)
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "role",
		EntityID:   fmt.Sprintf("%d", after["id"]),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(after),
		Details:    roleDetails(after),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del rol: %w", err)
	}
	return nil
}

// roleState es la vista auditable de un rol: nombre, descripción y capacidades.
func roleState(role Role, permissions []string) map[string]any {
	sorted := append([]string(nil), permissions...)
	sort.Strings(sorted)
	return map[string]any{
		"id":          role.ID,
		"name":        role.Name,
		"description": role.Description,
		"permissions": sorted,
	}
}

// roleDetails arma el detalle en JSON de un cambio de rol.
func roleDetails(state map[string]any) string {
	encoded, err := json.Marshal(state)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// isUniqueViolation reconoce el rechazo de la restricción única de la base.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE")
}
