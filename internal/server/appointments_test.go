package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// appointmentFrom devuelve el objeto appointment de una respuesta.
func appointmentFrom(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	appointment, _ := decodeMap(t, rec)["appointment"].(map[string]any)
	if appointment == nil {
		t.Fatalf("la respuesta no trae appointment: %s", rec.Body.String())
	}
	return appointment
}

// openAgenda habilita el 2026-10-20 completo para el profesional. Sin un bloque
// abierto la agenda rechaza cualquier cita, así que es el paso previo en las
// pruebas de HTTP.
func openAgenda(t *testing.T, h *harness, session *http.Cookie) {
	t.Helper()
	rec := h.request(t, http.MethodPost, "/api/appointments/availability",
		`{"starts_at":"2026-10-20T00:00:00Z","ends_at":"2026-10-21T00:00:00Z"}`, session)
	if rec.Code != http.StatusCreated {
		t.Fatalf("habilitar agenda: código = %d (%s)", rec.Code, rec.Body.String())
	}
}

// TestAppointmentAgendaRoundTripViaAPI recorre el camino completo por HTTP:
// alta, agenda del día, detalle con historia, reprogramación, inasistencia y el
// rechazo de cancelar una cita que ya no está agendada.
func TestAppointmentAgendaRoundTripViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	openAgenda(t, h, admin)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana María Ríos"}`, admin)
	if patient.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", patient.Code, patient.Body.String())
	}
	patientID := idFrom(t, patient, "patient")

	create := h.request(t, http.MethodPost, "/api/appointments",
		`{"patient_id":`+itoa(patientID)+`,"professional_id":`+itoa(adminID)+
			`,"starts_at":"2026-10-20T10:00:00Z","ends_at":"2026-10-20T10:30:00Z","specialty_code":"medicina_general"}`, admin)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear cita: código = %d (%s)", create.Code, create.Body.String())
	}
	appointment := appointmentFrom(t, create)
	appointmentID := int64(appointment["id"].(float64))
	if appointment["status"] != "scheduled" {
		t.Errorf("status = %v, se esperaba scheduled", appointment["status"])
	}
	if appointment["patient_name"] != "Ana María Ríos" {
		t.Errorf("patient_name = %v, se esperaba el nombre del paciente", appointment["patient_name"])
	}
	if appointment["professional_name"] != "Admin" {
		t.Errorf("professional_name = %v, se esperaba el nombre del profesional", appointment["professional_name"])
	}
	if appointment["duration_minutes"] != float64(30) {
		t.Errorf("duration_minutes = %v, se esperaban 30", appointment["duration_minutes"])
	}

	// La agenda del día incluye la cita; la del día siguiente, no.
	agenda := h.request(t, http.MethodGet,
		"/api/appointments?from=2026-10-20T00:00:00Z&to=2026-10-21T00:00:00Z", "", admin)
	if agenda.Code != http.StatusOK {
		t.Fatalf("leer agenda: código = %d (%s)", agenda.Code, agenda.Body.String())
	}
	if !contieneID(decodeMap(t, agenda)["appointments"], appointmentID) {
		t.Errorf("la cita no aparece en la agenda del día: %s", agenda.Body.String())
	}
	nextDay := h.request(t, http.MethodGet,
		"/api/appointments?from=2026-10-21T00:00:00Z&to=2026-10-22T00:00:00Z", "", admin)
	if contieneID(decodeMap(t, nextDay)["appointments"], appointmentID) {
		t.Errorf("la cita aparece en la agenda de otro día: %s", nextDay.Body.String())
	}
	// El desde y el hasta son obligatorios: sin ventana no hay agenda.
	if missing := h.request(t, http.MethodGet, "/api/appointments", "", admin); missing.Code != http.StatusUnprocessableEntity {
		t.Errorf("agenda sin ventana: código = %d, se esperaba %d", missing.Code, http.StatusUnprocessableEntity)
	}

	detail := h.request(t, http.MethodGet, "/api/appointments/"+itoa(appointmentID), "", admin)
	if detail.Code != http.StatusOK {
		t.Fatalf("leer cita: código = %d (%s)", detail.Code, detail.Body.String())
	}
	events, _ := decodeMap(t, detail)["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("la cita nació con %d eventos, se esperaba 1", len(events))
	}
	if first, _ := events[0].(map[string]any); first["kind"] != "created" {
		t.Errorf("el primer evento es %v, se esperaba created", first["kind"])
	}

	rescheduled := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/reschedule",
		`{"starts_at":"2026-10-20T11:00:00Z","ends_at":"2026-10-20T11:45:00Z","reason_code":"solicitud_del_paciente"}`, admin)
	if rescheduled.Code != http.StatusOK {
		t.Fatalf("reprogramar: código = %d (%s)", rescheduled.Code, rescheduled.Body.String())
	}
	moved := appointmentFrom(t, rescheduled)
	if moved["starts_at"] != "2026-10-20T11:00:00Z" {
		t.Errorf("starts_at = %v, se esperaba 11:00", moved["starts_at"])
	}
	if moved["duration_minutes"] != float64(45) {
		t.Errorf("duration_minutes = %v, se esperaban 45", moved["duration_minutes"])
	}

	after := decodeMap(t, h.request(t, http.MethodGet, "/api/appointments/"+itoa(appointmentID), "", admin))
	events, _ = after["events"].([]any)
	if len(events) != 2 {
		t.Fatalf("tras reprogramar hay %d eventos, se esperaban 2", len(events))
	}
	move, _ := events[1].(map[string]any)
	if move["kind"] != "rescheduled" {
		t.Errorf("el segundo evento es %v, se esperaba rescheduled", move["kind"])
	}
	if move["previous_starts_at"] != "2026-10-20T10:00:00Z" || move["new_starts_at"] != "2026-10-20T11:00:00Z" {
		t.Errorf("la reprogramación no guardó el antes y el después: %v", move)
	}

	noShow := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/no-show",
		`{"reason_code":"no_asistio"}`, admin)
	if noShow.Code != http.StatusOK {
		t.Fatalf("registrar inasistencia: código = %d (%s)", noShow.Code, noShow.Body.String())
	}
	if status := appointmentFrom(t, noShow)["status"]; status != "no_show" {
		t.Errorf("status = %v, se esperaba no_show", status)
	}

	cancel := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/cancel",
		`{"reason_code":"paciente_no_puede"}`, admin)
	if cancel.Code != http.StatusConflict {
		t.Errorf("cancelar una cita no agendada: código = %d, se esperaba %d", cancel.Code, http.StatusConflict)
	}
}

// TestAppointmentConflictsAndReasonsViaAPI verifica que el choque de horarios se
// informe como conflicto, que dos citas contiguas convivan y que los motivos
// salgan del catálogo cerrado.
func TestAppointmentConflictsAndReasonsViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	openAgenda(t, h, admin)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Carlos Pérez"}`, admin)
	patientID := idFrom(t, patient, "patient")
	base := `"patient_id":` + itoa(patientID) + `,"professional_id":` + itoa(adminID)

	first := h.request(t, http.MethodPost, "/api/appointments",
		`{`+base+`,"starts_at":"2026-10-20T10:00:00Z","ends_at":"2026-10-20T10:30:00Z"}`, admin)
	if first.Code != http.StatusCreated {
		t.Fatalf("crear la primera cita: código = %d (%s)", first.Code, first.Body.String())
	}

	overlap := h.request(t, http.MethodPost, "/api/appointments",
		`{`+base+`,"starts_at":"2026-10-20T10:15:00Z","ends_at":"2026-10-20T10:45:00Z"}`, admin)
	if overlap.Code != http.StatusConflict {
		t.Fatalf("cita superpuesta: código = %d, se esperaba %d (%s)", overlap.Code, http.StatusConflict, overlap.Body.String())
	}
	if message, _ := decodeMap(t, overlap)["error"].(string); !strings.Contains(message, "profesional") {
		t.Errorf("el conflicto no distingue al profesional: %q", message)
	}

	adjacent := h.request(t, http.MethodPost, "/api/appointments",
		`{`+base+`,"starts_at":"2026-10-20T10:30:00Z","ends_at":"2026-10-20T11:00:00Z"}`, admin)
	if adjacent.Code != http.StatusCreated {
		t.Errorf("cita contigua: código = %d, se esperaba %d (%s)", adjacent.Code, http.StatusCreated, adjacent.Body.String())
	}

	reasons := h.request(t, http.MethodGet, "/api/appointments/reasons?kind=cancel", "", admin)
	if reasons.Code != http.StatusOK {
		t.Fatalf("leer motivos: código = %d (%s)", reasons.Code, reasons.Body.String())
	}
	found := false
	items, _ := decodeMap(t, reasons)["reasons"].([]any)
	for _, item := range items {
		if reason, _ := item.(map[string]any); reason["code"] == "paciente_no_puede" {
			found = true
		}
	}
	if !found {
		t.Errorf("el catálogo de cancelación no trae paciente_no_puede: %s", reasons.Body.String())
	}

	if invalid := h.request(t, http.MethodGet, "/api/appointments/reasons?kind=inventado", "", admin); invalid.Code != http.StatusUnprocessableEntity {
		t.Errorf("tipo de motivo inventado: código = %d, se esperaba %d", invalid.Code, http.StatusUnprocessableEntity)
	}

	// Solo las cuentas que ejercen una especialidad se ofrecen como
	// profesionales: una cuenta sin especialidades no recibe pacientes.
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(adminID)+"/specialties",
		`{"codes":["medicine"]}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("asignar especialidad: código = %d (%s)", rec.Code, rec.Body.String())
	}

	professionals := h.request(t, http.MethodGet, "/api/appointments/professionals", "", admin)
	if professionals.Code != http.StatusOK {
		t.Fatalf("listar profesionales: código = %d (%s)", professionals.Code, professionals.Body.String())
	}
	if !contieneID(decodeMap(t, professionals)["professionals"], adminID) {
		t.Errorf("la cuenta activa no aparece entre los profesionales: %s", professionals.Body.String())
	}
	if filtrado := h.request(t, http.MethodGet, "/api/appointments/professionals?specialty=dentistry", "", admin); contieneID(decodeMap(t, filtrado)["professionals"], adminID) {
		t.Errorf("el filtro por especialidad no acota: %s", filtrado.Body.String())
	}
}

// TestAppointmentArrivalAndEncounterLinkViaAPI cierra la cita contra la atención
// que produjo la llegada y rechaza enlazarla dos veces.
func TestAppointmentArrivalAndEncounterLinkViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	openAgenda(t, h, admin)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Lucía Gómez"}`, admin)
	patientID := idFrom(t, patient, "patient")

	create := h.request(t, http.MethodPost, "/api/appointments",
		`{"patient_id":`+itoa(patientID)+`,"professional_id":`+itoa(adminID)+
			`,"starts_at":"2026-10-20T09:00:00Z","ends_at":"2026-10-20T09:30:00Z"}`, admin)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear cita: código = %d (%s)", create.Code, create.Body.String())
	}
	appointmentID := idFrom(t, create, "appointment")

	arrive := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/arrive", "", admin)
	if arrive.Code != http.StatusOK {
		t.Fatalf("registrar llegada: código = %d (%s)", arrive.Code, arrive.Body.String())
	}
	if status := appointmentFrom(t, arrive)["status"]; status != "arrived" {
		t.Fatalf("status = %v, se esperaba arrived", status)
	}

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"Consulta del día"}`, admin)
	if record.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", record.Code, record.Body.String())
	}
	recordID := idFrom(t, record, "record")

	link := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/link-encounter",
		`{"record_id":`+itoa(recordID)+`}`, admin)
	if link.Code != http.StatusOK {
		t.Fatalf("enlazar atención: código = %d (%s)", link.Code, link.Body.String())
	}
	linked := appointmentFrom(t, link)
	if linked["status"] != "completed" {
		t.Errorf("status = %v, se esperaba completed", linked["status"])
	}
	if linked["linked_record_id"] != float64(recordID) {
		t.Errorf("linked_record_id = %v, se esperaba %d", linked["linked_record_id"], recordID)
	}

	again := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/link-encounter",
		`{"record_id":`+itoa(recordID)+`}`, admin)
	if again.Code != http.StatusConflict {
		t.Errorf("enlazar dos veces: código = %d, se esperaba %d", again.Code, http.StatusConflict)
	}
}
