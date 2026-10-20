package server

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
)

// maxAttachmentUploadBytes acota el cuerpo de la petición de alta de un adjunto.
// El tope del contenido (25 MiB) lo vuelve a comprobar el servicio, que es la
// última barrera; aquí se deja un margen para las cabeceras y el delimitador del
// formulario multipart, de modo que un archivo justo en el límite no se rechace
// por el envoltorio.
const maxAttachmentUploadBytes int64 = 25<<20 + (1 << 20)

// --- Manejadores de adjuntos de la historia clínica ---

// handleListAttachments devuelve los adjuntos de una atención. Abrir la historia
// deja registro contra el paciente, igual que el resto de lecturas clínicas.
func (s *server) handleListAttachments(w http.ResponseWriter, r *http.Request) {
	if s.opts.Attachments == nil {
		writeError(w, http.StatusServiceUnavailable, "los adjuntos de la historia clínica no están disponibles")
		return
	}
	recordID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	attachments, err := s.opts.Attachments.AttachmentsForRecord(r.Context(), recordID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// Todos los adjuntos de una atención cuelgan del mismo paciente; alcanza el
	// primero para dejar el registro de acceso.
	if len(attachments) > 0 {
		s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(attachments[0].PatientID, 10), "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": attachmentJSON(attachments)})
}

// handleUploadAttachment registra un adjunto a partir de un formulario
// multipart. El archivo viaja en el campo "file" y el tipo de contenido, si se
// informa, en el campo "media_type".
func (s *server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Attachments == nil {
		writeError(w, http.StatusServiceUnavailable, "los adjuntos de la historia clínica no están disponibles")
		return
	}
	recordID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}

	// Primer tope: ni siquiera se parsea un cuerpo desproporcionado. El servicio
	// vuelve a comprobar el tope del contenido como última barrera.
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentUploadBytes)
	file, header, err := r.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "el adjunto supera el tamaño máximo permitido")
			return
		}
		writeError(w, http.StatusBadRequest, "el cuerpo de la petición no es válido")
		return
	}
	defer func() { _ = file.Close() }()

	attachment, err := s.opts.Attachments.Attach(r.Context(), currentRequest(r).user.ID, recordID,
		header.Filename, r.FormValue("media_type"), file)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"attachment": attachmentValue(attachment)})
}

// handleDownloadAttachment entrega el contenido de un adjunto. La lectura queda
// registrada contra el paciente dueño de la historia.
func (s *server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Attachments == nil {
		writeError(w, http.StatusServiceUnavailable, "los adjuntos de la historia clínica no están disponibles")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	attachment, content, err := s.opts.Attachments.Open(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer func() { _ = content.Close() }()

	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(attachment.PatientID, 10), "")

	w.Header().Set("Content-Type", attachment.MediaType)
	w.Header().Set("Content-Disposition", contentDisposition(attachment.Filename))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, content); err != nil {
		log.Printf("no se pudo transmitir el adjunto %d: %v", attachment.ID, err)
	}
}

// --- Traducción a JSON ---

// attachmentJSON traduce una lista de adjuntos a su forma JSON.
func attachmentJSON(attachments []clinical.Attachment) []map[string]any {
	out := make([]map[string]any, 0, len(attachments))
	for _, attachment := range attachments {
		out = append(out, attachmentValue(attachment))
	}
	return out
}

// attachmentValue traduce un adjunto a su forma JSON.
func attachmentValue(attachment clinical.Attachment) map[string]any {
	return map[string]any{
		"id":          attachment.ID,
		"record_id":   attachment.RecordID,
		"patient_id":  attachment.PatientID,
		"filename":    attachment.Filename,
		"media_type":  attachment.MediaType,
		"size_bytes":  attachment.SizeBytes,
		"sha256":      attachment.SHA256,
		"document_id": attachment.IssuedDocumentID,
		"uploaded_by": attachment.UploadedBy,
		"created_at":  formatTime(attachment.CreatedAt),
	}
}

// contentDisposition arma la cabecera del nombre de archivo entrecomillando y
// escapando el valor, de modo que un nombre con comillas o caracteres no ASCII
// no rompa la cabecera ni permita inyectar contenido.
func contentDisposition(filename string) string {
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if disposition == "" {
		return "attachment"
	}
	return disposition
}
