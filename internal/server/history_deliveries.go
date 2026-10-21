package server

import (
	"fmt"
	"log"
	"net/http"
	"strconv"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/historycopy"
)

// --- Copia de la historia clínica (Ley 1581, art. 24.1) ---
//
// Entregar la copia exige clinical.records.export: la capacidad separa al
// profesional de la secretaría, igual que la lectura de la historia. Listar las
// constancias exige clinical.records.read. La descarga se audita como un acceso
// más a la historia del paciente.

// historyDeliveryRequest es el cuerpo de la solicitud de copia.
type historyDeliveryRequest struct {
	Scope                 string `json:"scope"`
	FromDate              string `json:"from_date"`
	ToDate                string `json:"to_date"`
	RecipientName         string `json:"recipient_name"`
	RecipientDocument     string `json:"recipient_document"`
	RecipientRelationship string `json:"recipient_relationship"`
	Medium                string `json:"medium"`
	Notes                 string `json:"notes"`
	LegalBasis            string `json:"legal_basis"`
}

// handleDeliverClinicalHistory arma la copia, la guarda y registra la constancia.
func (s *server) handleDeliverClinicalHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.HistoryDeliveries == nil {
		writeError(w, http.StatusServiceUnavailable, "la copia de la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in historyDeliveryRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	delivery, err := s.opts.HistoryDeliveries.Deliver(r.Context(), currentRequest(r).user.ID, historycopy.Input{
		PatientID:             id,
		Scope:                 in.Scope,
		FromDate:              in.FromDate,
		ToDate:                in.ToDate,
		RecipientName:         in.RecipientName,
		RecipientDocument:     in.RecipientDocument,
		RecipientRelationship: in.RecipientRelationship,
		Medium:                in.Medium,
		Notes:                 in.Notes,
		LegalBasis:            in.LegalBasis,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"delivery": historyDeliveryJSON(delivery)})
}

// handleListHistoryDeliveries devuelve las constancias del paciente.
func (s *server) handleListHistoryDeliveries(w http.ResponseWriter, r *http.Request) {
	if s.opts.HistoryDeliveries == nil {
		writeError(w, http.StatusServiceUnavailable, "la copia de la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	items, err := s.opts.HistoryDeliveries.Deliveries(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, historyDeliveryJSON(item))
	}
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": out, "count": len(out)})
}

// handleDownloadHistoryDelivery entrega el ZIP después de comprobar que su
// huella coincide con la registrada.
func (s *server) handleDownloadHistoryDelivery(w http.ResponseWriter, r *http.Request) {
	if s.opts.HistoryDeliveries == nil {
		writeError(w, http.StatusServiceUnavailable, "la copia de la historia clínica no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	delivery, file, size, err := s.opts.HistoryDeliveries.OpenFile(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer func() { _ = file.Close() }()

	s.auditEvent(r, currentRequest(r).user.ID, "patient.clinical_history.download",
		"history_delivery", strconv.FormatInt(delivery.ID, 10), "")

	name := fmt.Sprintf("historia-clinica-%d-%d.zip", delivery.PatientID, delivery.ID)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDisposition(name))
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	if _, err := file.Seek(0, 0); err != nil {
		log.Printf("no se pudo reposicionar la copia %d: %v", delivery.ID, err)
		writeError(w, http.StatusInternalServerError, "no se pudo leer el archivo de la copia")
		return
	}
	http.ServeContent(w, r, name, delivery.DeliveredAt, file)
}

// --- Traducción a JSON ---

func historyDeliveryJSON(d historycopy.Delivery) map[string]any {
	return map[string]any{
		"id":                     d.ID,
		"patient_id":             d.PatientID,
		"patient_name":           d.PatientName,
		"patient_document":       d.PatientDocument,
		"scope":                  d.Scope,
		"from_date":              d.FromDate,
		"to_date":                d.ToDate,
		"record_count":           d.RecordCount,
		"attachment_count":       d.AttachmentCount,
		"records_hash":           d.RecordsHash,
		"content_sha256":         d.ContentSHA256,
		"content_size":           d.ContentSize,
		"recipient_name":         d.RecipientName,
		"recipient_document":     d.RecipientDocument,
		"recipient_relationship": d.RecipientRelationship,
		"legal_basis":            d.LegalBasis,
		"medium":                 d.Medium,
		"notes":                  d.Notes,
		"delivered_by":           d.DeliveredBy,
		"delivered_at":           formatTime(d.DeliveredAt),
	}
}
