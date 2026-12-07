package server

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// --- Roles y plantillas ---

// roleRequest es el cuerpo de alta o edición de un rol. En la edición, ausente
// significa "no cambiar" y una lista vacía significa "quitar todos".
type roleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	PresetKey   string   `json:"preset_key"`
	Permissions []string `json:"permissions"`
}

// handleListPresets devuelve las plantillas del producto para partir de ellas.
func (s *server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	presets := s.opts.Perms.Presets()
	items := make([]map[string]any, 0, len(presets))
	for _, preset := range presets {
		items = append(items, map[string]any{
			"key":         preset.Key,
			"name":        preset.Name,
			"description": preset.Description,
			"permissions": preset.Permissions,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": items})
}

// handleCreateRole crea un rol, opcionalmente a partir de una plantilla.
func (s *server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var in roleRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	role, err := s.opts.Perms.CreateRole(r.Context(), rc.user.ID, permissions.CreateRoleInput{
		Name:        in.Name,
		Description: in.Description,
		PresetKey:   in.PresetKey,
		Permissions: in.Permissions,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	detail, err := s.roleDetail(r, role.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"role": detail})
}

// handleGetRole devuelve un rol con sus capacidades.
func (s *server) handleGetRole(w http.ResponseWriter, r *http.Request) {
	id, ok := rolePathID(w, r)
	if !ok {
		return
	}
	detail, err := s.roleDetail(r, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": detail})
}

// handleUpdateRole reemplaza los datos y, si vienen, las capacidades del rol.
func (s *server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, ok := rolePathID(w, r)
	if !ok {
		return
	}
	var in roleRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)

	update := permissions.UpdateRoleInput{Permissions: in.Permissions}
	if in.Name != "" {
		update.Name = &in.Name
	}
	if in.Description != "" {
		update.Description = &in.Description
	}
	if _, err := s.opts.Perms.UpdateRole(r.Context(), rc.user.ID, id, update); err != nil {
		writeServiceError(w, err)
		return
	}
	detail, err := s.roleDetail(r, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": detail})
}

// roleDetail arma la respuesta de un rol con sus capacidades.
func (s *server) roleDetail(r *http.Request, id int64) (map[string]any, error) {
	role, err := s.opts.Perms.RoleByID(r.Context(), id)
	if err != nil {
		return nil, err
	}
	grants, err := s.opts.Perms.RolePermissions(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": role.ID, "name": role.Name, "description": role.Description,
		"is_system": role.IsSystem, "disabled": role.Disabled,
		"permissions": grants,
	}, nil
}

// handleEffective muestra el permiso efectivo de cada capacidad, con su origen:
// rol, excepción o ambos. Es la vista que explica por qué alguien puede algo.
func (s *server) handleEffective(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	user, err := s.opts.Users.ByID(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	principal := permissions.Principal{UserID: user.ID, RoleID: user.RoleID, IsSuperadmin: user.IsSuperadmin}

	effective, err := s.opts.Perms.EffectiveDetailed(r.Context(), principal)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	issues, err := s.opts.Perms.OverrideIssues(r.Context(), user.ID, user.RoleID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	items := make([]map[string]any, 0, len(effective))
	for _, permission := range effective {
		items = append(items, map[string]any{
			"key":       permission.Key,
			"granted":   permission.Granted,
			"from_role": permission.FromRole,
			"override":  string(permission.Override),
			"origin":    string(permission.Origin),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"effective": items, "issues": issues})
}

// --- Puesto compartido ---

// handleLock bloquea la sesión vigente.
func (s *server) handleLock(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "se requiere iniciar sesión")
		return
	}
	if err := s.opts.Sessions.Lock(r.Context(), cookie.Value); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, rc.user.ID, "session.lock", "session", strconv.FormatInt(rc.session.ID, 10), "")
	w.WriteHeader(http.StatusNoContent)
}

// handleUnlock quita el bloqueo de la sesión.
func (s *server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "se requiere iniciar sesión")
		return
	}
	if err := s.opts.Sessions.Unlock(r.Context(), cookie.Value); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, rc.user.ID, "session.unlock", "session", strconv.FormatInt(rc.session.ID, 10), "")
	w.WriteHeader(http.StatusNoContent)
}

// handlePINUsers lista las cuentas activas con PIN, para el cambio rápido.
func (s *server) handlePINUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.opts.Users.UsersWithPIN(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(users))
	for _, user := range users {
		items = append(items, map[string]any{
			"id": user.ID, "full_name": user.FullName, "username": user.Username,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": items})
}

// switchRequest es el cuerpo del cambio rápido de usuario.
type switchRequest struct {
	UserID int64  `json:"user_id"`
	PIN    string `json:"pin"`
}

// handleSwitch cierra la sesión actual y abre una para otra cuenta tras
// verificar el PIN. Los intentos fallidos se limitan por sesión.
func (s *server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	var in switchRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	if s.pinBlocked(rc.session.ID) {
		writeError(w, http.StatusTooManyRequests, "demasiados intentos de PIN: espere un minuto")
		return
	}

	target, err := s.opts.Users.ByID(r.Context(), in.UserID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	ok, err := s.opts.Users.VerifyPIN(r.Context(), in.UserID, auth.PersonCredential(in.PIN))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo verificar el PIN")
		return
	}
	if !ok {
		s.pinFailed(rc.session.ID)
		s.auditEvent(r, rc.user.ID, "session.switch_failed", "user", strconv.FormatInt(in.UserID, 10), "")
		writeError(w, http.StatusUnauthorized, "PIN incorrecto")
		return
	}
	s.pinReset(rc.session.ID)

	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "se requiere iniciar sesión")
		return
	}
	token, _, err := s.opts.Sessions.Switch(r.Context(), cookie.Value, target.ID, r.RemoteAddr)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	http.SetCookie(w, s.sessionCookie(token))
	s.auditEvent(r, rc.user.ID, "session.switch", "user", strconv.FormatInt(target.ID, 10), "")

	payload, err := s.identityPayload(r.Context(), target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// pinRequest es el cuerpo para definir el PIN propio.
type pinRequest struct {
	PIN string `json:"pin"`
}

// handleSetPIN define el PIN de la cuenta propia.
func (s *server) handleSetPIN(w http.ResponseWriter, r *http.Request) {
	var in pinRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.SetPIN(r.Context(), rc.user.ID, rc.user.ID, auth.PersonCredential(in.PIN)); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pinBlocked informa si la sesión agotó los intentos de PIN.
func (s *server) pinBlocked(sessionID int64) bool {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	failure, ok := s.pinFailures[sessionID]
	if !ok {
		return false
	}
	if time.Now().After(failure.expires) {
		delete(s.pinFailures, sessionID)
		return false
	}
	return failure.count >= pinMaxAttempts
}

// pinFailed suma un intento fallido y, al llegar al máximo, bloquea la
// comprobación por un minuto.
func (s *server) pinFailed(sessionID int64) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := time.Now()
	failure, ok := s.pinFailures[sessionID]
	if !ok || now.After(failure.expires) {
		failure = &pinFailure{}
		s.pinFailures[sessionID] = failure
	}
	failure.count++
	if failure.count >= pinMaxAttempts {
		failure.expires = now.Add(pinBlockWindow)
	} else {
		failure.expires = now.Add(pinIdleWindow)
	}
}

// pinReset borra el contador tras un acierto.
func (s *server) pinReset(sessionID int64) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	delete(s.pinFailures, sessionID)
}

// --- Auditoría ---

// handleAuditList devuelve la bitácora filtrada. La marca de tiempo es la del
// servidor; el cliente no puede retrofechar nada.
func (s *server) handleAuditList(w http.ResponseWriter, r *http.Request) {
	if s.opts.AuditReader == nil {
		writeError(w, http.StatusServiceUnavailable, "la consulta de auditoría no está disponible")
		return
	}
	events, err := s.opts.AuditReader.List(r.Context(), auditFilter(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": auditJSON(events), "count": len(events)})
}

// handleAuditExport entrega la bitácora filtrada en CSV y registra la
// exportación: sacar datos también es una acción que se audita.
func (s *server) handleAuditExport(w http.ResponseWriter, r *http.Request) {
	if s.opts.AuditReader == nil {
		writeError(w, http.StatusServiceUnavailable, "la exportación de auditoría no está disponible")
		return
	}
	rc := currentRequest(r)
	filter := auditFilter(r)
	filter.Limit = 1000

	events, err := s.opts.AuditReader.List(r.Context(), filter)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	filename := fmt.Sprintf("auditoria-%s.csv", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	// La marca de orden de bytes ayuda a Excel a reconocer UTF-8.
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return
	}
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"id", "occurred_at", "actor_id", "actor", "action", "entity_type", "entity_id", "before_hash", "after_hash", "details"})
	for _, event := range events {
		_ = writer.Write([]string{
			strconv.FormatInt(event.ID, 10),
			event.OccurredAt.UTC().Format(time.RFC3339Nano),
			formatInt(event.ActorID),
			event.ActorName,
			event.Action,
			event.EntityType,
			event.EntityID,
			event.BeforeHash,
			event.AfterHash,
			event.Details,
		})
	}
	writer.Flush()

	s.auditEvent(r, rc.user.ID, "audit.export", "audit_log", "",
		fmt.Sprintf(`{"rows":%d,"action":%q,"entity_type":%q,"entity_id":%q}`, len(events), filter.Action, filter.EntityType, filter.EntityID))
}

// handlePatientAccess devuelve las lecturas registradas de la historia de un
// paciente. El mecanismo existe desde ya; la fase clínica lo alimentará al abrir
// una historia, registrando la lectura contra el paciente.
func (s *server) handlePatientAccess(w http.ResponseWriter, r *http.Request) {
	if s.opts.AuditReader == nil {
		writeError(w, http.StatusServiceUnavailable, "el historial de accesos no está disponible")
		return
	}
	patient := strings.TrimSpace(r.PathValue("patient"))
	if patient == "" {
		writeError(w, http.StatusBadRequest, "falta el identificador del paciente")
		return
	}
	events, err := s.opts.AuditReader.List(r.Context(), audit.Filter{
		Action:     "patient.read",
		EntityType: "patient",
		EntityID:   patient,
		Limit:      200,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"patient": patient, "accesses": auditJSON(events), "count": len(events)})
}

// auditFilter interpreta los filtros de la consulta.
func auditFilter(r *http.Request) audit.Filter {
	query := r.URL.Query()
	filter := audit.Filter{
		Action:     strings.TrimSpace(query.Get("action")),
		EntityType: strings.TrimSpace(query.Get("entity_type")),
		EntityID:   strings.TrimSpace(query.Get("entity_id")),
	}
	if raw := query.Get("actor_id"); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			filter.ActorID = id
		}
	}
	if raw := query.Get("limit"); raw != "" {
		if limit, err := strconv.Atoi(raw); err == nil && limit > 0 {
			filter.Limit = limit
		}
	}
	if since, ok := auditTime(query.Get("since"), false); ok {
		filter.Since = since
	}
	if until, ok := auditTime(query.Get("until"), true); ok {
		filter.Until = until
	}
	return filter
}

// auditTime interpreta una fecha del filtro. Acepta una marca RFC3339 o una
// fecha sin hora; la fecha sin hora cubre el día completo en la zona horaria
// del equipo, que es la que ve quien consulta la bitácora.
func auditTime(raw string, endOfDay bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, true
	}
	parsed, err := time.ParseInLocation(time.DateOnly, raw, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	if endOfDay {
		return parsed.Add(24*time.Hour - time.Nanosecond), true
	}
	return parsed, true
}

// auditJSON serializa los eventos para la API.
func auditJSON(events []audit.Record) []map[string]any {
	items := make([]map[string]any, 0, len(events))
	for _, event := range events {
		items = append(items, map[string]any{
			"id":          event.ID,
			"occurred_at": event.OccurredAt,
			"actor_id":    event.ActorID,
			"actor":       event.ActorName,
			"action":      event.Action,
			"entity_type": event.EntityType,
			"entity_id":   event.EntityID,
			"before_hash": event.BeforeHash,
			"after_hash":  event.AfterHash,
			"details":     event.Details,
		})
	}
	return items
}

// formatInt omite el cero del actor del sistema.
func formatInt(v int64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatInt(v, 10)
}

// rolePathID lee el identificador de rol de la ruta.
func rolePathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "el identificador de rol no es válido")
		return 0, false
	}
	return id, true
}
