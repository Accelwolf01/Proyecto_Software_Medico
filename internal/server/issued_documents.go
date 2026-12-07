package server

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
)

// issueDocumentRequest es el cuerpo de la emisión de un documento.
type issueDocumentRequest struct {
	TypeCode  string            `json:"type_code"`
	PatientID int64             `json:"patient_id"`
	RecordID  int64             `json:"record_id"`
	Values    map[string]string `json:"values"`
}

// handleIssueDocument emite un documento: resuelve la plantilla vigente, numera,
// congela el contenido y devuelve el número y la huella.
func (s *server) handleIssueDocument(w http.ResponseWriter, r *http.Request) {
	if s.opts.Issuing == nil {
		writeError(w, http.StatusServiceUnavailable, "la emisión de documentos no está disponible")
		return
	}
	var in issueDocumentRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	issued, err := s.opts.Issuing.Issue(r.Context(), currentRequest(r).user.ID, documents.IssueInput{
		TypeCode:  in.TypeCode,
		PatientID: in.PatientID,
		RecordID:  in.RecordID,
		Values:    in.Values,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"document": issuedDocumentJSON(issued)})
}

// handleListIssuedDocuments lista los documentos emitidos, filtrados por
// paciente cuando se indica.
func (s *server) handleListIssuedDocuments(w http.ResponseWriter, r *http.Request) {
	if s.opts.Issuing == nil {
		writeError(w, http.StatusServiceUnavailable, "la emisión de documentos no está disponible")
		return
	}
	var patientID int64
	if raw := strings.TrimSpace(r.URL.Query().Get("patient_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "el identificador del paciente no es válido")
			return
		}
		patientID = id
	}
	items, err := s.opts.Issuing.List(r.Context(), patientID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, issuedDocumentJSON(item))
	}
	if patientID > 0 {
		// Abrir los documentos de un paciente es una lectura de su información.
		s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(patientID, 10), "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": out, "count": len(out)})
}

// handleGetIssuedDocument devuelve un documento emitido.
func (s *server) handleGetIssuedDocument(w http.ResponseWriter, r *http.Request) {
	if s.opts.Issuing == nil {
		writeError(w, http.StatusServiceUnavailable, "la emisión de documentos no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	issued, err := s.opts.Issuing.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": issuedDocumentJSON(issued)})
}

// handleDownloadIssuedPDF entrega el PDF emitido después de comprobar que el
// archivo coincide con la huella guardada.
func (s *server) handleDownloadIssuedPDF(w http.ResponseWriter, r *http.Request) {
	if s.opts.Issuing == nil {
		writeError(w, http.StatusServiceUnavailable, "la emisión de documentos no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	issued, content, err := s.opts.Issuing.PDF(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if issued.PatientID > 0 {
		s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(issued.PatientID, 10), "")
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", contentDisposition(issued.Number+".pdf"))
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(content); err != nil {
		// La respuesta ya empezó: solo queda dejarlo en el registro del servidor.
		log.Printf("no se pudo transmitir el PDF del documento %d: %v", issued.ID, err)
	}
}

// --- Traducción a JSON ---

func issuedDocumentJSON(d documents.Issued) map[string]any {
	return map[string]any{
		"id":                 d.ID,
		"type_code":          d.TypeCode,
		"type_name":          d.TypeName,
		"patient_id":         d.PatientID,
		"record_id":          d.RecordID,
		"patient_name":       d.PatientName,
		"patient_document":   d.PatientDocument,
		"sequence":           d.Sequence,
		"number":             d.Number,
		"title":              d.Title,
		"body":               d.Body,
		"content_hash":       d.ContentHash,
		"template_version":   d.TemplateVersion,
		"template_body_hash": d.TemplateBodyHash,
		"pdf_sha256":         d.PDFSHA256,
		"pdf_size":           d.PDFSize,
		"issued_by":          d.IssuedBy,
		"issuer":             d.IssuerName,
		"issued_at":          formatTime(d.IssuedAt),
	}
}
