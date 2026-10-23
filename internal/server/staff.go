package server

import (
	"net/http"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
)

// setSpecialtiesRequest es el cuerpo del reemplazo de especialidades de una cuenta.
type setSpecialtiesRequest struct {
	Codes []string `json:"codes"`
}

// handleListUserSpecialties devuelve qué especialidades ejerce una cuenta y
// cuáles puede ejercer. La pantalla de usuarios muestra la asignación vigente y
// ofrece solo las activas para agregar.
func (s *server) handleListUserSpecialties(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.opts.Users.ByID(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}

	assigned, err := s.opts.Catalog.SpecialtiesForUser(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// Se devuelve el catálogo completo con su bandera de activación: la pantalla
	// tiene que poder mostrar una especialidad desactivada que la cuenta ya
	// ejercía, para no borrarla sin querer al guardar.
	available, err := s.opts.Catalog.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":   id,
		"assigned":  assigned,
		"available": specialtyJSON(available),
	})
}

// handleSetUserSpecialties reemplaza la asignación de una cuenta. Cambiar quién
// ejerce qué es una decisión administrativa: queda en la bitácora.
func (s *server) handleSetUserSpecialties(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in setSpecialtiesRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	assigned, err := s.opts.Catalog.SetUserSpecialties(r.Context(), rc.user.ID, id, in.Codes)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user_id": id, "assigned": assigned})
}

// setPasswordRequest es el cuerpo de un restablecimiento de contraseña.
type setPasswordRequest struct {
	Password string `json:"password"`
}

// handleSetUserPassword restablece la contraseña de una cuenta. No devuelve ni
// registra el secreto: solo confirma. Al cambiarla se cierran las sesiones
// abiertas de esa cuenta.
func (s *server) handleSetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in setPasswordRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Password) == "" {
		writeError(w, http.StatusBadRequest, "la contraseña no puede quedar vacía")
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.SetPassword(r.Context(), rc.user.ID, id, auth.PersonCredential(in.Password)); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user_id": id, "updated": true})
}

// specialtiesListJSON arma la lista de códigos para la respuesta de usuarios.
func specialtiesListJSON(codes []string) []string {
	if codes == nil {
		return []string{}
	}
	return codes
}
