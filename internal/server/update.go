package server

import (
	"net/http"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/versioncheck"
)

// handleUpdateStatus informa si hay una versión más nueva publicada (T9.8).
//
// Cualquier usuario con sesión puede verlo: el aviso no expone datos clínicos
// ni de configuración, solo la versión y el enlace de descarga. Quien decide
// actualizar es el dueño del consultorio, pero la persona que está en la
// pantalla tiene que poder avisarle.
func (s *server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	status := versioncheck.Status{Current: s.opts.Version, Disabled: true}
	if s.opts.Update != nil {
		status = s.opts.Update.Status(r.Context())
	}
	writeJSON(w, http.StatusOK, status)
}
