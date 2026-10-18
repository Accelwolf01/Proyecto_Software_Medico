package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// handleSetupStatus informa si falta el arranque inicial.
func (s *server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"setup_required": s.isSetupRequired()})
}

// setupRequest es el cuerpo del arranque inicial.
type setupRequest struct {
	FullName string `json:"full_name"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleSetup crea el primer superadministrador. Solo funciona mientras no
// exista ningÃºn usuario; despuÃ©s queda cerrado.
func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !s.isSetupRequired() {
		writeError(w, http.StatusConflict, "el sistema ya fue configurado")
		return
	}

	var in setupRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	user, err := s.opts.Users.Create(r.Context(), 0, auth.CreateUserInput{
		Username:     in.Username,
		FullName:     in.FullName,
		Password:     auth.PersonCredential(in.Password),
		IsSuperadmin: true,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	s.setSetupComplete()
	if err := s.startSession(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "se creÃ³ el administrador, pero no se pudo iniciar sesiÃ³n")
		return
	}
	payload, err := s.identityPayload(r.Context(), user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	writeJSON(w, http.StatusCreated, payload)
}

// loginRequest es el cuerpo del inicio de sesiÃ³n.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleLogin valida las credenciales y abre una sesiÃ³n.
func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	user, err := s.opts.Users.Authenticate(r.Context(), in.Username, auth.PersonCredential(in.Password))
	if err != nil {
		// El intento fallido se audita sin actor. Nunca se registra la contraseÃ±a.
		s.auditEvent(r, 0, "session.login_failed", "user", "", fmt.Sprintf(`{"username":%q}`, in.Username))
		writeError(w, http.StatusUnauthorized, "usuario o contraseÃ±a incorrectos")
		return
	}

	if err := s.startSession(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo iniciar la sesiÃ³n")
		return
	}
	payload, err := s.identityPayload(r.Context(), user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleLogout cierra la sesiÃ³n vigente.
func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if err := s.opts.Sessions.Close(r.Context(), cookie.Value); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	http.SetCookie(w, s.clearSessionCookie())
	s.auditEvent(r, rc.user.ID, "session.logout", "session", strconv.FormatInt(rc.session.ID, 10), "")
	w.WriteHeader(http.StatusNoContent)
}

// handleMe devuelve la identidad y los permisos efectivos del usuario actual.
func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	payload, err := s.identityPayload(r.Context(), rc.user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleListPermissions devuelve el catÃ¡logo de capacidades declaradas.
func (s *server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	defs := s.opts.Perms.Registry().All()
	items := make([]map[string]string, 0, len(defs))
	for _, def := range defs {
		items = append(items, map[string]string{"key": def.Key, "module": def.Module, "description": def.Description})
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": items})
}

// handleListRoles devuelve los roles como datos, para asignarlos en la interfaz.
func (s *server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.opts.Perms.ListRoles(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		items = append(items, map[string]any{
			"id": role.ID, "name": role.Name, "description": role.Description,
			"is_system": role.IsSystem, "disabled": role.Disabled,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": items})
}

// handleListUsers lista las cuentas, sin exponer nunca la contraseÃ±a ni su hash.
func (s *server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.opts.Users.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(users))
	for _, user := range users {
		items = append(items, userJSON(user))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": items})
}

// createUserRequest es el cuerpo de alta de usuario.
type createUserRequest struct {
	FullName       string `json:"full_name"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	RoleID         int64  `json:"role_id"`
	IsSuperadmin   bool   `json:"is_superadmin"`
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
}

// handleCreateUser crea una cuenta y audita la acciÃ³n del administrador.
func (s *server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in createUserRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	user, err := s.opts.Users.Create(r.Context(), rc.user.ID, auth.CreateUserInput{
		Username:       in.Username,
		FullName:       in.FullName,
		Password:       auth.PersonCredential(in.Password),
		RoleID:         in.RoleID,
		IsSuperadmin:   in.IsSuperadmin,
		DocumentType:   in.DocumentType,
		DocumentNumber: in.DocumentNumber,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(user)})
}

// updateUserRequest usa punteros para distinguir un campo ausente de uno vacÃ­o.
type updateUserRequest struct {
	FullName     *string `json:"full_name"`
	RoleID       *int64  `json:"role_id"`
	IsSuperadmin *bool   `json:"is_superadmin"`
}

// handleUpdateUser edita los datos o el rol de una cuenta.
func (s *server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in updateUserRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	user, err := s.opts.Users.Update(r.Context(), rc.user.ID, id, auth.UpdateUserInput{
		FullName:     in.FullName,
		RoleID:       in.RoleID,
		IsSuperadmin: in.IsSuperadmin,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON(user)})
}

// handleDisableUser desactiva una cuenta, respetando la protecciÃ³n del Ãºltimo
// superadministrador activo.
func (s *server) handleDisableUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.Disable(r.Context(), rc.user.ID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEnableUser vuelve a habilitar una cuenta.
func (s *server) handleEnableUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.Enable(r.Context(), rc.user.ID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// overrideRequest es el cuerpo de una excepciÃ³n individual.
type overrideRequest struct {
	Permission string `json:"permission"`
	Effect     string `json:"effect"`
	Reason     string `json:"reason"`
}

// handleListOverrides devuelve las excepciones vigentes de un usuario.
func (s *server) handleListOverrides(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	overrides, err := s.opts.Perms.OverridesForUser(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(overrides))
	for _, override := range overrides {
		items = append(items, map[string]any{
			"permission": override.Permission,
			"effect":     string(override.Effect),
			"reason":     override.Reason,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"overrides": items})
}

// handleSetOverride concede o deniega un permiso a un usuario.
func (s *server) handleSetOverride(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in overrideRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Perms.SetOverride(r.Context(), rc.user.ID, id, in.Permission, permissions.Effect(in.Effect), in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user_id": id, "permission": in.Permission, "effect": in.Effect})
}

// handleDeleteOverride revoca una excepciÃ³n individual.
func (s *server) handleDeleteOverride(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	permission := r.PathValue("permission")
	rc := currentRequest(r)
	if err := s.opts.Perms.RevokeOverride(r.Context(), rc.user.ID, id, permission); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// identityPayload arma la respuesta con el usuario y sus permisos efectivos.
func (s *server) identityPayload(ctx context.Context, user auth.User) (map[string]any, error) {
	principal := permissions.Principal{UserID: user.ID, RoleID: user.RoleID, IsSuperadmin: user.IsSuperadmin}
	granted, err := s.effectivePermissions(ctx, principal)
	if err != nil {
		return nil, err
	}
	return map[string]any{"user": userJSON(user), "permissions": granted}, nil
}

// effectivePermissions devuelve las claves vigentes ordenadas.
func (s *server) effectivePermissions(ctx context.Context, p permissions.Principal) ([]string, error) {
	set, err := s.opts.Perms.Effective(ctx, p)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(set))
	for key, granted := range set {
		if granted {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// startSession crea la sesiÃ³n, entrega la cookie y audita el acceso.
func (s *server) startSession(w http.ResponseWriter, r *http.Request, user auth.User) error {
	token, session, err := s.opts.Sessions.Create(r.Context(), user.ID, r.RemoteAddr)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.sessionCookie(token))
	s.auditEvent(r, user.ID, "session.login", "session", strconv.FormatInt(session.ID, 10), "")
	return nil
}

// userJSON serializa un usuario sin contraseÃ±a ni hash.
func userJSON(user auth.User) map[string]any {
	out := map[string]any{
		"id":            user.ID,
		"username":      user.Username,
		"full_name":     user.FullName,
		"role_id":       user.RoleID,
		"is_superadmin": user.IsSuperadmin,
		"disabled":      user.Disabled(),
		"created_at":    user.CreatedAt,
	}
	if user.DocumentType != "" {
		out["document_type"] = user.DocumentType
	}
	if user.DocumentNumber != "" {
		out["document_number"] = user.DocumentNumber
	}
	return out
}

// pathID lee el identificador de la ruta y responde con un error si es invÃ¡lido.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "el identificador de usuario no es vÃ¡lido")
		return 0, false
	}
	return id, true
}
