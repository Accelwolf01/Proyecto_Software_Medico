package server

import (
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
)

// privacyNoticeDeliveryRequest es el cuerpo de la constancia de entrega. La
// versión, el cuerpo y el momento los pone el servidor.
type privacyNoticeDeliveryRequest struct {
	RecipientName         string `json:"recipient_name"`
	RecipientDocument     string `json:"recipient_document"`
	RecipientRelationship string `json:"recipient_relationship"`
	Medium                string `json:"medium"`
	Notes                 string `json:"notes"`
}

// handleRecordPrivacyNoticeDelivery registra la entrega del aviso de privacidad
// vigente y devuelve la constancia con la versión que se entregó.
func (s *server) handleRecordPrivacyNoticeDelivery(w http.ResponseWriter, r *http.Request) {
	if s.opts.Deliveries == nil {
		writeError(w, http.StatusServiceUnavailable, "la entrega del aviso de privacidad no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in privacyNoticeDeliveryRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	delivery, err := s.opts.Deliveries.RecordPrivacyNoticeDelivery(r.Context(), currentRequest(r).user.ID, documents.PrivacyNoticeDeliveryInput{
		PatientID:             patientID,
		RecipientName:         in.RecipientName,
		RecipientDocument:     in.RecipientDocument,
		RecipientRelationship: in.RecipientRelationship,
		Medium:                in.Medium,
		Notes:                 in.Notes,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"delivery": privacyNoticeDeliveryJSON(delivery)})
}

// handleListPrivacyNoticeDeliveries lista las constancias de entrega del
// paciente, en orden cronológico.
func (s *server) handleListPrivacyNoticeDeliveries(w http.ResponseWriter, r *http.Request) {
	if s.opts.Deliveries == nil {
		writeError(w, http.StatusServiceUnavailable, "la entrega del aviso de privacidad no está disponible")
		return
	}
	patientID, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	items, err := s.opts.Deliveries.PrivacyNoticeDeliveries(r.Context(), patientID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, privacyNoticeDeliveryJSON(item))
	}
	// Abrir las constancias de un paciente es una lectura de su información.
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(patientID, 10), "")
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": out, "count": len(out)})
}

func privacyNoticeDeliveryJSON(d documents.PrivacyNoticeDelivery) map[string]any {
	return map[string]any{
		"id":                     d.ID,
		"patient_id":             d.PatientID,
		"template_version_id":    d.TemplateVersionID,
		"template_version":       d.TemplateVersion,
		"title":                  d.Title,
		"body":                   d.Body,
		"body_hash":              d.BodyHash,
		"recipient_name":         d.RecipientName,
		"recipient_document":     d.RecipientDocument,
		"recipient_relationship": d.RecipientRelationship,
		"medium":                 d.Medium,
		"notes":                  d.Notes,
		"delivered_by":           d.DeliveredBy,
		"delivered_at":           formatTime(d.DeliveredAt),
	}
}
