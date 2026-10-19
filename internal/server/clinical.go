package server

import (
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// --- Manejadores de historia clínica ---

// encounterRequest es el cuerpo de alta de una atención.
type encounterRequest struct {
	Content        string `json:"content"`
	ProfessionalID int64  `json:"professional_id"`
}

// draftRequest es el cuerpo de edición de un borrador.
type draftRequest struct {
	Content string `json:"content"`
}

// correctionRequest es el cuerpo de una nota aclaratoria.
type correctionRequest struct {
	PreviousText   string `json:"previous_text"`
	CorrectedText  string `json:"corrected_text"`
	Reason         string `json:"reason"`
	ProfessionalID int64  `json:"professional_id"`
}

// registerClinical registra las rutas de la historia clínica. Cada ruta declara
// el permiso que exige; ninguna decide por su cuenta si el usuario puede.
func (s *server) registerClinical() {
	if s.opts.Clinical == nil {
		return
	}
	mux := s.mux
	mux.HandleFunc("POST /api/patients/{id}/clinical/records", s.authGuard(accessPermission, permClinicalWrite, s.handleCreateEncounter))
	mux.HandleFunc("GET /api/patients/{id}/clinical/records", s.authGuard(accessPermission, permClinicalRead, s.handlePatientTimeline))
	mux.HandleFunc("GET /api/clinical/records/{id}", s.authGuard(accessPermission, permClinicalRead, s.handleGetClinicalRecord))
	mux.HandleFunc("PUT /api/clinical/records/{id}", s.authGuard(accessPermission, permClinicalWrite, s.handleUpdateDraft))
	mux.HandleFunc("POST /api/clinical/records/{id}/sign", s.authGuard(accessPermission, permClinicalSign, s.handleSignRecord))
	mux.HandleFunc("POST /api/clinical/records/{id}/corrections", s.authGuard(accessPermission, permClinicalCorrect, s.handleCreateCorrection))

	// Adjuntos de la atención: parte de la historia clínica. Listar y descargar
	// exigen lectura clínica; subir, escritura clínica.
	mux.HandleFunc("GET /api/clinical/records/{id}/attachments", s.authGuard(accessPermission, permClinicalRead, s.handleListAttachments))
	mux.HandleFunc("POST /api/clinical/records/{id}/attachments", s.authGuard(accessPermission, permClinicalWrite, s.handleUploadAttachment))
	mux.HandleFunc("GET /api/clinical/attachments/{id}", s.authGuard(accessPermission, permClinicalRead, s.handleDownloadAttachment))
}

func (s *server) handleCreateEncounter(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in encounterRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	record, err := s.opts.Clinical.CreateEncounter(r.Context(), currentRequest(r).user.ID, clinical.EncounterInput{
		PatientID:      patientID,
		ProfessionalID: in.ProfessionalID,
		Content:        in.Content,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"record": clinicalJSON(record)})
}

// handlePatientTimeline devuelve la historia de un paciente en orden de alta: el
// original y su aclaración quedan contiguos. Abrir la historia deja registro
// contra el paciente, que es lo que alimenta la consulta de accesos (art. 24.2).
func (s *server) handlePatientTimeline(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	records, err := s.opts.Clinical.TimelineForPatient(r.Context(), patientID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(patientID, 10), "")

	payload := make([]map[string]any, 0, len(records))
	for _, record := range records {
		payload = append(payload, clinicalJSON(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"patient_id": patientID, "records": payload, "count": len(payload)})
}

// handleGetClinicalRecord devuelve un registro y sus aclaraciones.
func (s *server) handleGetClinicalRecord(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	record, err := s.opts.Clinical.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	corrections, err := s.opts.Clinical.CorrectionsFor(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(record.PatientID, 10), "")

	items := make([]map[string]any, 0, len(corrections))
	for _, correction := range corrections {
		items = append(items, clinicalJSON(correction))
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": clinicalJSON(record), "corrections": items})
}

func (s *server) handleUpdateDraft(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in draftRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	record, err := s.opts.Clinical.UpdateDraft(r.Context(), currentRequest(r).user.ID, id, in.Content)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": clinicalJSON(record)})
}

func (s *server) handleSignRecord(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	record, err := s.opts.Clinical.Sign(r.Context(), currentRequest(r).user.ID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": clinicalJSON(record)})
}

func (s *server) handleCreateCorrection(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	originalID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in correctionRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	correction, err := s.opts.Clinical.CreateCorrection(r.Context(), currentRequest(r).user.ID, originalID, clinical.CorrectionInput{
		PreviousText:   in.PreviousText,
		CorrectedText:  in.CorrectedText,
		Reason:         in.Reason,
		ProfessionalID: in.ProfessionalID,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"record": clinicalJSON(correction)})
}

// --- Traducción a JSON ---

func clinicalJSON(record clinical.Record) map[string]any {
	var corrects any
	if record.CorrectsRecordID > 0 {
		corrects = record.CorrectsRecordID
	}
	return map[string]any{
		"id":                 record.ID,
		"patient_id":         record.PatientID,
		"kind":               string(record.Kind),
		"professional_id":    record.ProfessionalID,
		"content":            record.Content,
		"corrects_record_id": corrects,
		"previous_text":      record.PreviousText,
		"corrected_text":     record.CorrectedText,
		"reason":             record.Reason,
		"created_by":         record.CreatedBy,
		"created_at":         formatTime(record.CreatedAt),
		"updated_at":         formatTime(record.UpdatedAt),
		"signed_by":          record.SignedBy,
		"signed_at":          formatTime(record.SignedAt),
		"signed":             record.Signed(),
		"chain_seq":          record.ChainSeq,
		"entry_hash":         record.EntryHash,
	}
}

// permClinical* son accesos cortos al catálogo de permisos.
var (
	permClinicalRead    = permissions.PermClinicalRead
	permClinicalWrite   = permissions.PermClinicalWrite
	permClinicalSign    = permissions.PermClinicalSign
	permClinicalCorrect = permissions.PermClinicalCorrect
)
