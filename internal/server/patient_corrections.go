package server

import (
	"net/http"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// --- Manejadores de correcciones administrativas ---

// administrativeCorrectionRequest es el cuerpo de una corrección administrativa:
// quién la solicita, por qué, y qué datos cambian (clave -> valor nuevo).
type administrativeCorrectionRequest struct {
	RequestedBy string            `json:"requested_by"`
	Reason      string            `json:"reason"`
	Changes     map[string]string `json:"changes"`
}

// handleListAdministrativeCorrections devuelve el historial de correcciones
// administrativas de un paciente. Solo lee la ficha: exige patients.read.
func (s *server) handleListAdministrativeCorrections(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	items, err := s.opts.Patients.AdministrativeCorrections(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"corrections": correctionJSON(items)})
}

// handleCorrectAdministrativeData corrige datos administrativos a solicitud del
// titular y devuelve la corrección registrada junto con la ficha refrescada.
func (s *server) handleCorrectAdministrativeData(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in administrativeCorrectionRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	correction, err := s.opts.Patients.CorrectAdministrativeData(r.Context(), currentRequest(r).user.ID, id, patients.CorrectionInput{
		RequestedBy: in.RequestedBy,
		Reason:      in.Reason,
		Changes:     in.Changes,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	patient, err := s.opts.Patients.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"correction": correctionJSON([]patients.AdministrativeCorrection{correction})[0],
		"patient":    patientJSON(patient),
	})
}

// --- Traducción a JSON ---

// correctionJSON serializa las correcciones administrativas con su detalle.
func correctionJSON(items []patients.AdministrativeCorrection) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, correction := range items {
		out = append(out, map[string]any{
			"id":           correction.ID,
			"patient_id":   correction.PatientID,
			"corrected_by": correction.CorrectedBy,
			"requested_by": correction.RequestedBy,
			"reason":       correction.Reason,
			"created_at":   formatTime(correction.CreatedAt),
			"changes":      correctionChangeJSON(correction.Changes),
		})
	}
	return out
}

// correctionChangeJSON serializa el antes y el después de cada dato corregido.
func correctionChangeJSON(changes []patients.CorrectionChange) []map[string]any {
	out := make([]map[string]any, 0, len(changes))
	for _, change := range changes {
		out = append(out, map[string]any{
			"field_key":   change.FieldKey,
			"field_label": change.FieldLabel,
			"before":      change.Before,
			"after":       change.After,
		})
	}
	return out
}

// permPatientsAdministrativeCorrection es el acceso corto a la capacidad que
// exige registrar una corrección administrativa.
var permPatientsAdministrativeCorrection = permissions.PermPatientsAdministrativeCorrection
