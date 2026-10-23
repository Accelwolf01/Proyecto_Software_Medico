package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/appointments"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// --- Manejadores de la agenda ---
//
// Ver la agenda exige appointments.read; crear, mover y cambiar su estado,
// appointments.manage. Las escrituras quedan auditadas dentro del servicio, por
// lo que aquí no se auditan. La agenda es aditiva: ninguna ruta elimina una cita.

// appointmentRequest es el cuerpo del alta de una cita.
type appointmentRequest struct {
	PatientID      int64  `json:"patient_id"`
	ProfessionalID int64  `json:"professional_id"`
	StartsAt       string `json:"starts_at"`
	EndsAt         string `json:"ends_at"`
	Notes          string `json:"notes"`
	SpecialtyCode  string `json:"specialty_code"`
}

// rescheduleRequest es el cuerpo de una reprogramación: el horario nuevo y su
// motivo de la lista cerrada.
type rescheduleRequest struct {
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	ReasonCode string `json:"reason_code"`
	ReasonText string `json:"reason_text"`
}

// appointmentReasonRequest es el cuerpo de una cancelación o una inasistencia.
type appointmentReasonRequest struct {
	ReasonCode string `json:"reason_code"`
	ReasonText string `json:"reason_text"`
}

// linkEncounterRequest es el cuerpo del cierre de una cita contra su atención.
type linkEncounterRequest struct {
	RecordID int64 `json:"record_id"`
}

// availabilityRequest es el cuerpo con el que se habilita una ventana de agenda.
// Si professional_id viene en el cuerpo y el usuario tiene permiso de admin,
// se usa ese profesional; si no, se usa el usuario de la sesión (para que cada
// profesional habilite su propia agenda).
type availabilityRequest struct {
	StartsAt       string `json:"starts_at"`
	EndsAt         string `json:"ends_at"`
	Notes          string `json:"notes"`
	ProfessionalID int64  `json:"professional_id,omitempty"`
}

// handleAgenda devuelve las citas que solapan la ventana pedida. El desde y el
// hasta son obligatorios y los calcula la interfaz: el servidor no adivina qué
// es "hoy" para el consultorio. professional_id vacío incluye a todos.
func (s *server) handleAgenda(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	query := r.URL.Query()
	from, ok := agendaInstant(w, query.Get("from"), "el desde de la agenda")
	if !ok {
		return
	}
	to, ok := agendaInstant(w, query.Get("to"), "el hasta de la agenda")
	if !ok {
		return
	}
	var professionalID int64
	if raw := strings.TrimSpace(query.Get("professional_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "el identificador del profesional no es válido")
			return
		}
		professionalID = id
	}

	items, err := s.opts.Appointments.Agenda(r.Context(), from, to, professionalID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":         formatTime(from),
		"to":           formatTime(to),
		"appointments": appointmentJSONMany(items),
	})
}

// handleGetAppointment devuelve una cita con su historia completa.
func (s *server) handleGetAppointment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	appointment, err := s.opts.Appointments.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	events, err := s.opts.Appointments.Events(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"appointment": appointmentJSON(appointment),
		"events":      appointmentEventJSON(events),
	})
}

// handleCreateAppointment registra una cita.
func (s *server) handleCreateAppointment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	var in appointmentRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	starts, ok := agendaInstant(w, in.StartsAt, "el inicio de la cita")
	if !ok {
		return
	}
	ends, ok := agendaInstant(w, in.EndsAt, "el fin de la cita")
	if !ok {
		return
	}
	appointment, err := s.opts.Appointments.Create(r.Context(), currentRequest(r).user.ID, appointments.CreateInput{
		PatientID:      in.PatientID,
		ProfessionalID: in.ProfessionalID,
		StartsAt:       starts,
		EndsAt:         ends,
		Notes:          in.Notes,
		SpecialtyCode:  in.SpecialtyCode,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"appointment": appointmentJSON(appointment)})
}

// handleRescheduleAppointment mueve una cita agendada a un horario nuevo.
func (s *server) handleRescheduleAppointment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in rescheduleRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	starts, ok := agendaInstant(w, in.StartsAt, "el inicio de la cita")
	if !ok {
		return
	}
	ends, ok := agendaInstant(w, in.EndsAt, "el fin de la cita")
	if !ok {
		return
	}
	appointment, err := s.opts.Appointments.Reschedule(r.Context(), currentRequest(r).user.ID, id, appointments.RescheduleInput{
		StartsAt:   starts,
		EndsAt:     ends,
		ReasonCode: in.ReasonCode,
		ReasonText: in.ReasonText,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appointment": appointmentJSON(appointment)})
}

// handleCancelAppointment cancela una cita agendada. La cita no se borra.
func (s *server) handleCancelAppointment(w http.ResponseWriter, r *http.Request) {
	s.changeAppointmentStatus(w, r, s.opts.Appointments.Cancel)
}

// handleNoShowAppointment registra que el paciente no asistió.
func (s *server) handleNoShowAppointment(w http.ResponseWriter, r *http.Request) {
	s.changeAppointmentStatus(w, r, s.opts.Appointments.MarkNoShow)
}

// handleArriveAppointment registra la llegada del paciente. No requiere cuerpo.
func (s *server) handleArriveAppointment(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	appointment, err := s.opts.Appointments.MarkArrived(r.Context(), currentRequest(r).user.ID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appointment": appointmentJSON(appointment)})
}

// changeAppointmentStatus comparte el camino de la cancelación y la
// inasistencia: ambas exigen un motivo de la lista cerrada y devuelven la cita
// actualizada. El manejador se recibe ya ligado a su método del servicio.
func (s *server) changeAppointmentStatus(w http.ResponseWriter, r *http.Request,
	change func(ctx context.Context, actorID, id int64, reasonCode, reasonText string) (appointments.Appointment, error)) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in appointmentReasonRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	appointment, err := change(r.Context(), currentRequest(r).user.ID, id, in.ReasonCode, in.ReasonText)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appointment": appointmentJSON(appointment)})
}

// handleLinkAppointmentEncounter cierra la cita contra la atención que produjo
// la llegada del paciente.
func (s *server) handleLinkAppointmentEncounter(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in linkEncounterRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	appointment, err := s.opts.Appointments.LinkEncounter(r.Context(), currentRequest(r).user.ID, id, in.RecordID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appointment": appointmentJSON(appointment)})
}

// handleAppointmentProfessionals devuelve las cuentas activas que pueden recibir
// citas, para el filtro y el alta sin exigir el permiso de usuarios. Solo
// aparecen quienes ejercen al menos una especialidad: una cuenta sin especialidad
// no atiende pacientes, y con ?specialty= se acota a una en particular.
func (s *server) handleAppointmentProfessionals(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	specialty := strings.TrimSpace(r.URL.Query().Get("specialty"))
	items, err := s.opts.Appointments.Professionals(r.Context(), specialty)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, professional := range items {
		out = append(out, map[string]any{
			"id":          professional.ID,
			"full_name":   professional.FullName,
			"specialties": professional.Specialties,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"professionals": out})
}

// handleAppointmentReasons devuelve la lista cerrada de motivos de un tipo:
// cancel, no_show o reschedule.
func (s *server) handleAppointmentReasons(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	reasons, err := s.opts.Appointments.Reasons(r.Context(), kind)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reasons": appointmentReasonJSON(reasons)})
}

// handleAvailability devuelve los bloques abiertos que solapan la ventana
// pedida. El desde y el hasta son obligatorios, igual que en la agenda.
func (s *server) handleAvailability(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	query := r.URL.Query()
	from, ok := agendaInstant(w, query.Get("from"), "el desde de la disponibilidad")
	if !ok {
		return
	}
	to, ok := agendaInstant(w, query.Get("to"), "el hasta de la disponibilidad")
	if !ok {
		return
	}
	var professionalID int64
	if raw := strings.TrimSpace(query.Get("professional_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "el identificador del profesional no es válido")
			return
		}
		professionalID = id
	}

	blocks, err := s.opts.Appointments.Availability(r.Context(), from, to, professionalID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":   formatTime(from),
		"to":     formatTime(to),
		"blocks": availabilityJSONMany(blocks),
	})
}

// handleCreateAvailability habilita una ventana de agenda.
// Si professional_id viene en el cuerpo y el usuario tiene permiso de admin
// (appointments.manage), se usa ese profesional; si no, se usa el usuario
// de la sesión (para que cada profesional habilite su propia agenda).
func (s *server) handleCreateAvailability(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	var in availabilityRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	starts, ok := agendaInstant(w, in.StartsAt, "el inicio de la disponibilidad")
	if !ok {
		return
	}
	ends, ok := agendaInstant(w, in.EndsAt, "el fin de la disponibilidad")
	if !ok {
		return
	}

	// Determinar el profesional: si se envía professional_id y el usuario
	// tiene permiso de admin (appointments.manage), se usa ese; si no, el de la sesión.
	professionalID := currentRequest(r).user.ID
	if in.ProfessionalID != 0 {
		rc := currentRequest(r)
		// Verificar si el usuario tiene permiso de admin para crear disponibilidad para otro profesional
		hasManage, err := s.opts.Perms.Has(r.Context(), rc.principal, "appointments.manage")
		if err == nil && hasManage {
			professionalID = in.ProfessionalID
		}
	}

	block, err := s.opts.Appointments.CreateAvailability(r.Context(), professionalID, appointments.AvailabilityInput{
		StartsAt: starts,
		EndsAt:   ends,
		Notes:    in.Notes,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"block": availabilityJSON(block)})
}

// handleCancelAvailability cierra el bloque indicado. No lo borra: la agenda es
// aditiva y el cierre queda auditado.
func (s *server) handleCancelAvailability(w http.ResponseWriter, r *http.Request) {
	if s.opts.Appointments == nil {
		writeError(w, http.StatusServiceUnavailable, "la agenda no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	block, err := s.opts.Appointments.CancelAvailability(r.Context(), currentRequest(r).user.ID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"block": availabilityJSON(block)})
}

// agendaInstant interpreta un instante ISO 8601 con zona. La interfaz envía los
// límites del día local convertidos a un instante absoluto; el servidor nunca
// interpreta una hora sin zona como si fuera la suya.
func agendaInstant(w http.ResponseWriter, value, label string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, label+" no es un instante válido")
		return time.Time{}, false
	}
	return parsed, true
}

// --- Traducción a JSON ---

func appointmentJSONMany(items []appointments.Appointment) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, appointmentJSON(item))
	}
	return out
}

func appointmentJSON(appointment appointments.Appointment) map[string]any {
	return map[string]any{
		"id":                appointment.ID,
		"patient_id":        appointment.PatientID,
		"patient_name":      appointment.PatientName,
		"professional_id":   appointment.ProfessionalID,
		"professional_name": appointment.ProfessionalName,
		"starts_at":         formatTime(appointment.StartsAt),
		"ends_at":           formatTime(appointment.EndsAt),
		"duration_minutes":  appointment.DurationMinutes,
		"status":            string(appointment.Status),
		"notes":             appointment.Notes,
		"specialty_code":    appointment.SpecialtyCode,
		"linked_record_id":  appointment.LinkedRecordID,
		"created_by":        appointment.CreatedBy,
		"created_at":        formatTime(appointment.CreatedAt),
		"updated_at":        formatTime(appointment.UpdatedAt),
	}
}

func appointmentEventJSON(items []appointments.Event) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, event := range items {
		out = append(out, map[string]any{
			"id":                 event.ID,
			"appointment_id":     event.AppointmentID,
			"kind":               string(event.Kind),
			"actor_id":           event.ActorID,
			"actor_name":         event.ActorName,
			"occurred_at":        formatTime(event.OccurredAt),
			"reason_code":        event.ReasonCode,
			"reason_text":        event.ReasonText,
			"previous_starts_at": optTime(event.PreviousStartsAt),
			"new_starts_at":      optTime(event.NewStartsAt),
			"previous_ends_at":   optTime(event.PreviousEndsAt),
			"new_ends_at":        optTime(event.NewEndsAt),
			"linked_record_id":   event.LinkedRecordID,
		})
	}
	return out
}

func availabilityJSONMany(items []appointments.Availability) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, availabilityJSON(item))
	}
	return out
}

func availabilityJSON(block appointments.Availability) map[string]any {
	return map[string]any{
		"id":                block.ID,
		"professional_id":   block.ProfessionalID,
		"professional_name": block.ProfessionalName,
		"starts_at":         formatTime(block.StartsAt),
		"ends_at":           formatTime(block.EndsAt),
		"notes":             block.Notes,
		"created_by":        block.CreatedBy,
		"created_at":        formatTime(block.CreatedAt),
		"cancelled_by":      block.CancelledBy,
		"cancelled_at":      optTime(block.CancelledAt),
	}
}

func appointmentReasonJSON(items []appointments.Reason) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, reason := range items {
		out = append(out, map[string]any{
			"code":     reason.Code,
			"label":    reason.Label,
			"kind":     reason.Kind,
			"position": reason.Position,
		})
	}
	return out
}

// permAppointmentsRead y permAppointmentsManage son los accesos cortos a las
// capacidades de la agenda.
var (
	permAppointmentsRead         = permissions.PermAppointmentsRead
	permAppointmentsManage       = permissions.PermAppointmentsManage
	permAppointmentsAvailability = permissions.PermAppointmentsAvailability
)
