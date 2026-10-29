package server

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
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

	// Archivo central (T8.9): archivar historia inactiva, recuperar al volver.
	mux.HandleFunc("GET /api/patients/{id}/clinical/active", s.authGuard(accessPermission, permClinicalRead, s.handleActiveTimeline))
	mux.HandleFunc("GET /api/patients/{id}/clinical/archived", s.authGuard(accessPermission, permClinicalRead, s.handleArchivedTimeline))
	mux.HandleFunc("POST /api/patients/{id}/clinical/archive", s.authGuard(accessPermission, permClinicalWrite, s.handleArchivePatientHistory))
	mux.HandleFunc("POST /api/patients/{id}/clinical/restore-archive", s.authGuard(accessPermission, permClinicalWrite, s.handleRestoreArchivedHistory))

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

	// Reunir IDs de atenciones (KindEncounter) para traer sus documentos emitidos.
	var encounterIDs []int64
	var corrected []int64
	for _, record := range records {
		if record.Kind == clinical.KindEncounter {
			encounterIDs = append(encounterIDs, record.ID)
		}
		if record.Kind == clinical.KindCorrection && record.CorrectsRecordID > 0 {
			corrected = append(corrected, record.CorrectsRecordID)
		}
	}

	// Documentos de las atenciones (para mostrar en la línea de tiempo).
	encounterDocs, err := s.documentsForRecords(r, encounterIDs)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	// Documentos afectados por aclaraciones (para el aviso en la corrección).
	affected, err := s.documentsForRecords(r, corrected)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	payload := make([]map[string]any, 0, len(records))
	for _, record := range records {
		item := clinicalJSON(record)
		if record.Kind == clinical.KindEncounter {
			item["documents"] = issuedRefs(encounterDocs[record.ID])
		}
		if record.Kind == clinical.KindCorrection {
			item["affected_documents"] = issuedRefs(affected[record.CorrectsRecordID])
		}
		payload = append(payload, item)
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

	affected, err := s.documentsForRecords(r, []int64{record.ID})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(corrections))
	for _, correction := range corrections {
		item := clinicalJSON(correction)
		item["affected_documents"] = issuedRefs(affected[correction.CorrectsRecordID])
		items = append(items, item)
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
	item := clinicalJSON(correction)
	affected, err := s.documentsForRecords(r, []int64{originalID})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	item["affected_documents"] = issuedRefs(affected[originalID])
	writeJSON(w, http.StatusCreated, map[string]any{"record": item})
}

// documentsForRecords devuelve los documentos emitidos adjuntos a las
// atenciones indicadas. El aviso no amplía permisos: sin documents.read la
// respuesta no incluye documentos.
func (s *server) documentsForRecords(r *http.Request, recordIDs []int64) (map[int64][]documents.Issued, error) {
	if s.opts.Issuing == nil || len(recordIDs) == 0 {
		return nil, nil
	}
	if s.opts.Perms != nil {
		ok, err := s.opts.Perms.Has(r.Context(), currentRequest(r).principal, permDocumentsRead)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
	}
	return s.opts.Issuing.ForRecords(r.Context(), recordIDs)
}

// issuedRefs reduce un documento emitido a lo que necesita el aviso: número,
// tipo y título. El PDF se consulta en su propia pantalla.
func issuedRefs(list []documents.Issued) []map[string]any {
	refs := make([]map[string]any, 0, len(list))
	for _, issued := range list {
		refs = append(refs, map[string]any{
			"id":        issued.ID,
			"type_code": issued.TypeCode,
			"type_name": issued.TypeName,
			"number":    issued.Number,
			"title":     issued.Title,
			"issued_at": formatTime(issued.IssuedAt),
		})
	}
	return refs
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
		"archived":           record.Archived(),
		"archived_at":        formatTime(record.ArchivedAt),
		"archived_by":        record.ArchivedBy,
		"archive_reason":     record.ArchiveReason,
	}
}

// handleActiveTimeline devuelve la ventana de gestión (solo registros NO archivados).
func (s *server) handleActiveTimeline(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	records, err := s.opts.Clinical.ActiveTimelineForPatient(r.Context(), patientID)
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

// handleArchivedTimeline devuelve el archivo central (solo registros archivados).
func (s *server) handleArchivedTimeline(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	records, err := s.opts.Clinical.ArchivedTimelineForPatient(r.Context(), patientID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(records))
	for _, record := range records {
		payload = append(payload, clinicalJSON(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"patient_id": patientID, "records": payload, "count": len(payload)})
}

// archiveRequest es el cuerpo para archivar una historia.
type archiveRequest struct {
	Reason       string `json:"reason"`
	InactiveDays int    `json:"inactive_days,omitempty"` // default 1095 (3 años)
}

// handleArchivePatientHistory archiva la historia inactiva de un paciente.
func (s *server) handleArchivePatientHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in archiveRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	archived, err := s.opts.Clinical.ArchivePatientHistory(r.Context(), currentRequest(r).user.ID, clinical.ArchiveInput{
		PatientID:    patientID,
		Reason:       in.Reason,
		InactiveDays: in.InactiveDays,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"archived_count": archived,
		"message":        fmt.Sprintf("%d registro(s) archivado(s). El paciente ya no aparece en la ventana de gestión.", archived),
	})
}

// handleRestoreArchivedHistory recupera la historia archivada cuando el paciente vuelve.
func (s *server) handleRestoreArchivedHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Clinical == nil {
		writeError(w, http.StatusServiceUnavailable, "la historia clínica no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	record, err := s.opts.Clinical.RestoreArchivedHistory(r.Context(), currentRequest(r).user.ID, patientID, 0)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"record":  clinicalJSON(record),
		"message": "Historia archivada recuperada. Se creó una nueva atención de 'recuperación de archivo'.",
	})
}

// permClinical* son accesos cortos al catálogo de permisos.
var (
	permClinicalRead    = permissions.PermClinicalRead
	permClinicalWrite   = permissions.PermClinicalWrite
	permClinicalSign    = permissions.PermClinicalSign
	permClinicalCorrect = permissions.PermClinicalCorrect
	permClinicalExport  = permissions.PermClinicalExport
)
