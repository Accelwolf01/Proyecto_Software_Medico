package server

import (
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// --- Manejadores de alergias y antecedentes ---
//
// Las alergias y los antecedentes son contenido clínico del paciente. Leerlos
// exige el permiso clínico de lectura y registrarlos o resolverlos el de
// escritura. Las escrituras ya quedan auditadas dentro del servicio, por lo que
// aquí no se auditan; abrir cualquiera de las dos listas sí deja registro contra
// el paciente, igual que abrir su ficha.

// allergyRequest es el cuerpo de registro de una alergia.
type allergyRequest struct {
	Substance string `json:"substance"`
	Reaction  string `json:"reaction"`
	Notes     string `json:"notes"`
}

// historyRequest es el cuerpo de registro de un antecedente.
type historyRequest struct {
	Category    string `json:"category"`
	Description string `json:"description"`
	Detail      string `json:"detail"`
}

// handleListAllergies devuelve el historial completo de alergias del paciente y,
// además, las vigentes.
func (s *server) handleListAllergies(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	all, err := s.opts.Patients.AllergiesForPatient(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	current, err := s.opts.Patients.CurrentAllergies(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]any{
		"allergies":         allergyJSON(all),
		"current_allergies": allergyJSON(current),
	})
}

// handleRecordAllergy registra una alergia del paciente.
func (s *server) handleRecordAllergy(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in allergyRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	allergy, err := s.opts.Patients.RecordAllergy(r.Context(), currentRequest(r).user.ID, patients.AllergyInput{
		PatientID: id,
		Substance: in.Substance,
		Reaction:  in.Reaction,
		Notes:     in.Notes,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"allergy": allergyJSON([]patients.Allergy{allergy})[0]})
}

// handleResolveAllergy deja de considerar vigente una alergia sin borrarla.
func (s *server) handleResolveAllergy(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	allergyID, ok := pathInt(w, r, "allergyID")
	if !ok {
		return
	}
	var in revokeRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := s.opts.Patients.ResolveAllergy(r.Context(), currentRequest(r).user.ID, allergyID, in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolved": true})
}

// handleListHistory devuelve el historial completo de antecedentes del paciente
// y, además, los vigentes.
func (s *server) handleListHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	all, err := s.opts.Patients.HistoryForPatient(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	current, err := s.opts.Patients.CurrentHistory(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]any{
		"history":         historyJSON(all),
		"current_history": historyJSON(current),
	})
}

// handleRecordHistory registra un antecedente del paciente.
func (s *server) handleRecordHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in historyRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	entry, err := s.opts.Patients.RecordHistory(r.Context(), currentRequest(r).user.ID, patients.HistoryInput{
		PatientID:   id,
		Category:    in.Category,
		Description: in.Description,
		Detail:      in.Detail,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"history_entry": historyJSON([]patients.HistoryEntry{entry})[0]})
}

// handleResolveHistory deja de considerar vigente un antecedente sin borrarlo.
func (s *server) handleResolveHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	historyID, ok := pathInt(w, r, "historyID")
	if !ok {
		return
	}
	var in revokeRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := s.opts.Patients.ResolveHistory(r.Context(), currentRequest(r).user.ID, historyID, in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolved": true})
}

// --- Traducción a JSON ---

func allergyJSON(items []patients.Allergy) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, allergy := range items {
		out = append(out, map[string]any{
			"id":             allergy.ID,
			"patient_id":     allergy.PatientID,
			"substance":      allergy.Substance,
			"reaction":       allergy.Reaction,
			"notes":          allergy.Notes,
			"registered_by":  allergy.RegisteredBy,
			"created_at":     formatTime(allergy.CreatedAt),
			"resolved":       allergy.Resolved(),
			"resolved_at":    optTime(allergy.ResolvedAt),
			"resolve_reason": allergy.ResolveReason,
		})
	}
	return out
}

func historyJSON(items []patients.HistoryEntry) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, entry := range items {
		out = append(out, map[string]any{
			"id":             entry.ID,
			"patient_id":     entry.PatientID,
			"category":       entry.Category,
			"description":    entry.Description,
			"detail":         entry.Detail,
			"registered_by":  entry.RegisteredBy,
			"created_at":     formatTime(entry.CreatedAt),
			"resolved":       entry.Resolved(),
			"resolved_at":    optTime(entry.ResolvedAt),
			"resolve_reason": entry.ResolveReason,
		})
	}
	return out
}
