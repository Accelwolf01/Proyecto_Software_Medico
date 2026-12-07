package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// --- Reportes operativos ---
//
// Los reportes agregan información que ya existe; no crean ni modifican datos.
// El rango es obligatorio y lo calcula la interfaz: el servidor no adivina qué
// es "hoy" para el consultorio, igual que en la agenda. Los instantes se
// comparan como texto porque todos se guardan en RFC3339 UTC de ancho fijo.
//
// Lo que se exporta son conteos, no datos personales: el CSV sirve para revisar
// la operación del consultorio sin sacar historias clínicas del sistema.

// reportWindow es el rango de fechas ya validado, en UTC.
type reportWindow struct {
	from time.Time
	to   time.Time
}

// reportWindowFrom valida el desde y el hasta del reporte. El hasta es
// exclusivo: la interfaz manda la medianoche del día siguiente al último día
// incluido, para no perder las atenciones de la tarde.
func reportWindowFrom(w http.ResponseWriter, r *http.Request) (reportWindow, bool) {
	query := r.URL.Query()
	from, ok := agendaInstant(w, query.Get("from"), "el desde del reporte")
	if !ok {
		return reportWindow{}, false
	}
	to, ok := agendaInstant(w, query.Get("to"), "el hasta del reporte")
	if !ok {
		return reportWindow{}, false
	}
	if !to.After(from) {
		writeError(w, http.StatusUnprocessableEntity, "el hasta del reporte debe ser posterior al desde")
		return reportWindow{}, false
	}
	return reportWindow{from: from.UTC(), to: to.UTC()}, true
}

// reportSpecialtyRow es una línea del reporte de pacientes por especialidad.
type reportSpecialtyRow struct {
	Code         string `json:"code"`
	Label        string `json:"label"`
	Patients     int64  `json:"patients"`
	Appointments int64  `json:"appointments"`
	Cancelled    int64  `json:"cancelled"`
}

// reportPatientsSection reúne el padrón y su uso por especialidad. Available es
// falso cuando la cuenta no puede leer pacientes o citas: la sección se muestra
// vacía en lugar de revelar conteos que no podría abrir de otra forma.
type reportPatientsSection struct {
	Available   bool                 `json:"available"`
	Total       int64                `json:"total"`
	Active      int64                `json:"active"`
	Disabled    int64                `json:"disabled"`
	Created     int64                `json:"created"`
	BySpecialty []reportSpecialtyRow `json:"by_specialty"`
}

// reportAppointmentsSection cuenta las citas del período por estado y las
// desglosa por profesional, por motivo de cancelación, por quién canceló y por
// motivo de inasistencia. Los dos primeros desgloses se leen de la cita, que se
// ubica por su hora; los otros dos de los eventos, que se ubican por el momento
// en que ocurrieron: una cita agendada en el período puede cancelarse después.
type reportAppointmentsSection struct {
	Available         bool                    `json:"available"`
	Total             int64                   `json:"total"`
	ByStatus          map[string]int64        `json:"by_status"`
	ByProfessional    []reportProfessionalRow `json:"by_professional"`
	CancelledByReason []reportReasonRow       `json:"cancelled_by_reason"`
	CancelledByUser   []reportActorRow        `json:"cancelled_by_user"`
	NoShowByReason    []reportReasonRow       `json:"no_show_by_reason"`
}

// reportProfessionalRow es una línea del reporte por profesional.
type reportProfessionalRow struct {
	UserID    int64  `json:"user_id"`
	Name      string `json:"name"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Arrived   int64  `json:"arrived"`
	Cancelled int64  `json:"cancelled"`
	NoShow    int64  `json:"no_show"`
}

// reportReasonRow cuenta eventos de la agenda por el motivo que se eligió al
// registrarlos. La etiqueta sale del catálogo, que es dato y no código.
type reportReasonRow struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// reportActorRow cuenta eventos de la agenda por la persona que los registró.
// Responde "quién canceló", que es la pregunta que el consultorio hace cuando
// un paciente reclama.
type reportActorRow struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Count  int64  `json:"count"`
}

// reportOverviewSection es el tablero del dueño: la foto del período en una
// sola línea. Las tasas se calculan sobre el total de citas para que dos
// períodos se puedan comparar sin abrir el desglose.
type reportOverviewSection struct {
	Available     bool    `json:"available"`
	PatientsSeen  int64   `json:"patients_seen"`
	Appointments  int64   `json:"appointments"`
	Completed     int64   `json:"completed"`
	Cancelled     int64   `json:"cancelled"`
	NoShow        int64   `json:"no_show"`
	CancelledRate float64 `json:"cancelled_rate"`
	NoShowRate    float64 `json:"no_show_rate"`
}

// reportRecallRow es un paciente al que hay que llamar. Lleva teléfono porque
// el propósito de la lista es la llamada, y por eso la sección exige también el
// permiso del padrón.
type reportRecallRow struct {
	PatientID int64  `json:"patient_id"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	LastVisit string `json:"last_visit"`
	DaysSince int64  `json:"days_since_last_visit"`
}

// reportRecallSection reúne a los pacientes atendidos antes del período que no
// tienen ninguna cita desde entonces. El total cuenta a todos; la lista se
// recorta para que la pantalla no se vuelva una lista telefónica.
type reportRecallSection struct {
	Available bool              `json:"available"`
	Total     int64             `json:"total"`
	Patients  []reportRecallRow `json:"patients"`
}

// reportRecallLimit es cuántos pacientes se listan en la pantalla. La lista está
// ordenada por atención más reciente: quien dejó de venir hace poco es el más
// probable que vuelva.
const reportRecallLimit = 50

// reportRate devuelve el porcentaje con un decimal. Sin citas no hay tasa que
// informar y se devuelve cero, no una división por cero.
func reportRate(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(part)*1000/float64(total)) / 10
}

// reportClinicalSection cuenta atenciones y correcciones del período.
type reportClinicalSection struct {
	Available   bool  `json:"available"`
	Total       int64 `json:"total"`
	Encounters  int64 `json:"encounters"`
	Corrections int64 `json:"corrections"`
	Signed      int64 `json:"signed"`
	Drafts      int64 `json:"drafts"`
}

// reportStorageSection describe cuánto ocupa la instalación y sus respaldos.
type reportStorageSection struct {
	Available     bool   `json:"available"`
	DatabaseBytes int64  `json:"database_bytes"`
	Backups       int64  `json:"backups"`
	BackupBytes   int64  `json:"backup_bytes"`
	LastBackupAt  string `json:"last_backup_at"`
}

// reportPayload es la respuesta del resumen.
type reportPayload struct {
	From         string                    `json:"from"`
	To           string                    `json:"to"`
	Overview     reportOverviewSection     `json:"overview"`
	Patients     reportPatientsSection     `json:"patients"`
	Appointments reportAppointmentsSection `json:"appointments"`
	Recall       reportRecallSection       `json:"recall"`
	Clinical     reportClinicalSection     `json:"clinical"`
	Storage      reportStorageSection      `json:"storage"`
}

// handleReportSummary devuelve todos los reportes del período en una sola
// respuesta: la pantalla los muestra juntos y así una sola lectura se audita.
func (s *server) handleReportSummary(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "los reportes no están disponibles")
		return
	}
	window, ok := reportWindowFrom(w, r)
	if !ok {
		return
	}

	payload, err := s.buildReport(r.Context(), window, s.reportPermissions(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron generar los reportes")
		return
	}

	rc := currentRequest(r)
	s.auditEvent(r, rc.user.ID, "reports.view", "reports", "",
		fmt.Sprintf(`{"from":%q,"to":%q}`, payload.From, payload.To))

	writeJSON(w, http.StatusOK, payload)
}

// handleReportExport entrega una sección del reporte en CSV. El tipo elegido
// decide las columnas; el rango es el mismo que usa la pantalla.
func (s *server) handleReportExport(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "los reportes no están disponibles")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("type"))
	switch kind {
	case "patients", "appointments", "agenda", "recall", "clinical", "storage":
	default:
		writeError(w, http.StatusUnprocessableEntity, "el tipo de reporte no es válido")
		return
	}
	// El formato por defecto es CSV para no romper los enlaces que ya existían.
	format := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}
	switch format {
	case "csv", "pdf":
	default:
		writeError(w, http.StatusUnprocessableEntity, "el formato del reporte no es válido")
		return
	}
	window, ok := reportWindowFrom(w, r)
	if !ok {
		return
	}

	payload, err := s.buildReport(r.Context(), window, s.reportPermissions(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron generar los reportes")
		return
	}
	if !reportSectionAvailable(payload, kind) {
		writeError(w, http.StatusForbidden, "su cuenta no tiene permiso para exportar este reporte")
		return
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	rc := currentRequest(r)

	if format == "pdf" {
		var buffer bytes.Buffer
		if err := writeReportPDF(&buffer, kind, payload); err != nil {
			writeError(w, http.StatusInternalServerError, "no se pudo generar el PDF del reporte")
			return
		}
		filename := fmt.Sprintf("reporte-%s-%s.pdf", kind, stamp)
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		if _, err := w.Write(buffer.Bytes()); err != nil {
			return
		}
		s.auditEvent(r, rc.user.ID, "reports.export", "reports", kind,
			fmt.Sprintf(`{"type":%q,"format":"pdf","from":%q,"to":%q}`, kind, payload.From, payload.To))
		return
	}

	filename := fmt.Sprintf("reporte-%s-%s.csv", kind, stamp)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	// La marca de orden de bytes ayuda a Excel a reconocer UTF-8.
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return
	}
	writer := csv.NewWriter(w)
	writeReportCSV(writer, kind, payload)
	writer.Flush()

	s.auditEvent(r, rc.user.ID, "reports.export", "reports", kind,
		fmt.Sprintf(`{"type":%q,"format":"csv","from":%q,"to":%q}`, kind, payload.From, payload.To))
}

// reportPermissions devuelve el conjunto de permisos efectivos de la cuenta. Si
// no se pueden resolver, el reporte queda sin secciones: es preferible una
// pantalla vacía a filtrar conteos que la cuenta no puede justificar.
func (s *server) reportPermissions(r *http.Request) map[string]bool {
	allowed := map[string]bool{}
	keys, err := s.effectivePermissions(r.Context(), currentRequest(r).principal)
	if err != nil {
		return allowed
	}
	for _, key := range keys {
		allowed[key] = true
	}
	return allowed
}

// reportSectionAvailable indica si la cuenta puede ver la sección pedida. Cada
// sección exige los mismos permisos que las pantallas que la alimentan, para
// cumplir T10.4: un reporte no revela un dato que no se podría abrir aparte.
func reportSectionAvailable(payload reportPayload, kind string) bool {
	switch kind {
	case "patients":
		return payload.Patients.Available
	case "appointments":
		return payload.Appointments.Available
	case "agenda":
		// El desglose de agenda revela quién atiende, quién canceló y por qué:
		// exige el mismo permiso que la pantalla de citas.
		return payload.Appointments.Available
	case "recall":
		return payload.Recall.Available
	case "clinical":
		return payload.Clinical.Available
	case "storage":
		return payload.Storage.Available
	}
	return false
}

// buildReport arma las secciones del reporte para un rango, solo para los
// permisos concedidos.
func (s *server) buildReport(ctx context.Context, window reportWindow, allowed map[string]bool) (reportPayload, error) {
	from := formatTime(window.from)
	to := formatTime(window.to)
	payload := reportPayload{From: from, To: to}
	payload.Appointments.ByStatus = map[string]int64{}

	// Pacientes por especialidad cruza el padrón con las citas: sin ambos
	// permisos no hay forma de mostrar la tabla completa.
	if allowed["patients.read"] && allowed["appointments.read"] {
		patients, err := s.reportPatients(ctx, from, to)
		if err != nil {
			return reportPayload{}, err
		}
		payload.Patients = patients
	}
	if allowed["appointments.read"] {
		appointments, err := s.reportAppointments(ctx, from, to)
		if err != nil {
			return reportPayload{}, err
		}
		payload.Appointments = appointments

		overview, err := s.reportOverview(ctx, from, to)
		if err != nil {
			return reportPayload{}, err
		}
		payload.Overview = overview

		// La lista de recuperación lleva nombre y teléfono: sin el permiso del
		// padrón no se arma, aunque la cuenta pueda ver la agenda.
		if allowed["patients.read"] {
			recall, err := s.reportRecall(ctx, from, to)
			if err != nil {
				return reportPayload{}, err
			}
			payload.Recall = recall
		}
	}
	if allowed["clinical.records.read"] {
		clinical, err := s.reportClinical(ctx, from, to)
		if err != nil {
			return reportPayload{}, err
		}
		payload.Clinical = clinical
	}
	if allowed["backup.run"] {
		storage, err := s.reportStorage(ctx)
		if err != nil {
			return reportPayload{}, err
		}
		payload.Storage = storage
	}

	return payload, nil
}

// reportPatients cuenta el padrón y lo agrupa por la especialidad de las citas
// del período. Las citas canceladas se informan aparte: ocuparon agenda, pero no
// representan pacientes atendidos.
func (s *server) reportPatients(ctx context.Context, from, to string) (reportPatientsSection, error) {
	section := reportPatientsSection{Available: true}
	var active, disabled, created sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN disabled_at IS NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN disabled_at IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN created_at >= ? AND created_at < ? THEN 1 ELSE 0 END), 0)
		FROM patients`, from, to).
		Scan(&section.Total, &active, &disabled, &created)
	if err != nil {
		return reportPatientsSection{}, err
	}
	section.Active = active.Int64
	section.Disabled = disabled.Int64
	section.Created = created.Int64

	rows, err := s.db.QueryContext(ctx, `
		SELECT
			a.specialty_code,
			COALESCE(sp.label, ''),
			COUNT(DISTINCT a.patient_id),
			COUNT(*),
			COALESCE(SUM(CASE WHEN a.status = 'cancelled' THEN 1 ELSE 0 END), 0)
		FROM appointments a
		LEFT JOIN specialties sp ON sp.code = a.specialty_code
		WHERE a.starts_at >= ? AND a.starts_at < ?
		GROUP BY a.specialty_code
		ORDER BY COUNT(*) DESC, a.specialty_code`, from, to)
	if err != nil {
		return reportPatientsSection{}, err
	}
	defer rows.Close()

	section.BySpecialty = make([]reportSpecialtyRow, 0)
	for rows.Next() {
		var row reportSpecialtyRow
		if err := rows.Scan(&row.Code, &row.Label, &row.Patients, &row.Appointments, &row.Cancelled); err != nil {
			return reportPatientsSection{}, err
		}
		section.BySpecialty = append(section.BySpecialty, row)
	}
	return section, rows.Err()
}

// reportAppointments cuenta las citas del período por estado. Todos los estados
// posibles arrancan en cero para que la pantalla no cambie de forma según haya
// o no datos.
func (s *server) reportAppointments(ctx context.Context, from, to string) (reportAppointmentsSection, error) {
	section := reportAppointmentsSection{
		Available: true,
		ByStatus: map[string]int64{
			"scheduled": 0,
			"arrived":   0,
			"cancelled": 0,
			"no_show":   0,
			"completed": 0,
		},
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT status, COUNT(*)
		FROM appointments
		WHERE starts_at >= ? AND starts_at < ?
		GROUP BY status`, from, to)
	if err != nil {
		return reportAppointmentsSection{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return reportAppointmentsSection{}, err
		}
		section.ByStatus[status] = count
		section.Total += count
	}
	if err := rows.Err(); err != nil {
		return reportAppointmentsSection{}, err
	}
	if err := s.reportAppointmentBreakdowns(ctx, from, to, &section); err != nil {
		return reportAppointmentsSection{}, err
	}
	return section, nil
}

// reportAppointmentBreakdowns completa los desgloses que explican la agenda:
// quién atiende, por qué se canceló, quién canceló y por qué no asistió. Se
// consultan aparte de los conteos por estado porque el rango se aplica a otra
// columna en cada caso: la cita se ubica por su hora y el evento por su sello.
func (s *server) reportAppointmentBreakdowns(ctx context.Context, from, to string, section *reportAppointmentsSection) error {
	section.ByProfessional = make([]reportProfessionalRow, 0)
	professionals, err := s.db.QueryContext(ctx, `
		SELECT a.professional_id, u.full_name, COUNT(*),
			COALESCE(SUM(CASE WHEN a.status = 'completed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN a.status = 'arrived' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN a.status = 'cancelled' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN a.status = 'no_show' THEN 1 ELSE 0 END), 0)
		FROM appointments a
		JOIN users u ON u.id = a.professional_id
		WHERE a.starts_at >= ? AND a.starts_at < ?
		GROUP BY a.professional_id, u.full_name
		ORDER BY COUNT(*) DESC, u.full_name, a.professional_id`, from, to)
	if err != nil {
		return err
	}
	defer professionals.Close()
	for professionals.Next() {
		var row reportProfessionalRow
		if err := professionals.Scan(&row.UserID, &row.Name, &row.Total,
			&row.Completed, &row.Arrived, &row.Cancelled, &row.NoShow); err != nil {
			return err
		}
		section.ByProfessional = append(section.ByProfessional, row)
	}
	if err := professionals.Err(); err != nil {
		return err
	}

	if section.CancelledByReason, err = s.reportReasons(ctx, "cancelled", "cancel", from, to); err != nil {
		return err
	}
	if section.NoShowByReason, err = s.reportReasons(ctx, "no_show", "no_show", from, to); err != nil {
		return err
	}

	section.CancelledByUser = make([]reportActorRow, 0)
	users, err := s.db.QueryContext(ctx, `
		SELECT e.actor_id, u.full_name, COUNT(*)
		FROM appointment_events e
		JOIN users u ON u.id = e.actor_id
		WHERE e.kind = 'cancelled' AND e.occurred_at >= ? AND e.occurred_at < ?
		GROUP BY e.actor_id, u.full_name
		ORDER BY COUNT(*) DESC, u.full_name, e.actor_id`, from, to)
	if err != nil {
		return err
	}
	defer users.Close()
	for users.Next() {
		var row reportActorRow
		if err := users.Scan(&row.UserID, &row.Name, &row.Count); err != nil {
			return err
		}
		section.CancelledByUser = append(section.CancelledByUser, row)
	}
	return users.Err()
}

// reportReasons cuenta los eventos de un tipo por su motivo. La etiqueta sale
// del catálogo de motivos; un motivo que ya no esté en la lista se informa por
// su código en lugar de desaparecer del conteo.
func (s *server) reportReasons(ctx context.Context, eventKind, reasonKind, from, to string) ([]reportReasonRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.reason_code, COALESCE(r.label, 'Sin motivo registrado'), COUNT(*)
		FROM appointment_events e
		LEFT JOIN appointment_reasons r ON r.kind = ? AND r.code = e.reason_code
		WHERE e.kind = ? AND e.occurred_at >= ? AND e.occurred_at < ?
		GROUP BY e.reason_code, r.label
		ORDER BY COUNT(*) DESC, r.label, e.reason_code`, reasonKind, eventKind, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]reportReasonRow, 0)
	for rows.Next() {
		var row reportReasonRow
		if err := rows.Scan(&row.Code, &row.Label, &row.Count); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// reportOverview arma el tablero del dueño con una sola lectura: cuántas citas
// hubo, cuántas se atendieron, cuántas se cayeron y a cuántos pacientes distintos
// se atendió. "Atendido" es la cita cerrada contra una atención: la que llegó y
// se fue sin consulta no cuenta como paciente visto.
func (s *server) reportOverview(ctx context.Context, from, to string) (reportOverviewSection, error) {
	section := reportOverviewSection{Available: true}
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'cancelled' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'no_show' THEN 1 ELSE 0 END), 0),
			COUNT(DISTINCT CASE WHEN status = 'completed' THEN patient_id END)
		FROM appointments
		WHERE starts_at >= ? AND starts_at < ?`, from, to).
		Scan(&section.Appointments, &section.Completed, &section.Cancelled,
			&section.NoShow, &section.PatientsSeen)
	if err != nil {
		return reportOverviewSection{}, err
	}
	section.CancelledRate = reportRate(section.Cancelled, section.Appointments)
	section.NoShowRate = reportRate(section.NoShow, section.Appointments)
	return section, nil
}

// reportRecall lista a los pacientes que se atendieron antes del período y no
// tienen ninguna cita desde entonces: la lista con la que el consultorio llama
// para recuperarlos. Una cita cancelada no cuenta como volver; una agendada sí,
// porque el paciente ya tiene su próximo turno.
func (s *server) reportRecall(ctx context.Context, from, to string) (reportRecallSection, error) {
	section := reportRecallSection{Available: true, Patients: make([]reportRecallRow, 0)}

	// La condición es la misma para el total y para la lista: se escribe una vez
	// y se reutiliza, para que no se separen con el tiempo.
	const base = `
		SELECT p.id, p.full_name, p.phone, MAX(a.starts_at) AS last_visit
		FROM patients p
		JOIN appointments a ON a.patient_id = p.id AND a.status = 'completed'
		WHERE p.disabled_at IS NULL
		GROUP BY p.id, p.full_name, p.phone
		HAVING MAX(a.starts_at) < ?
		   AND NOT EXISTS (
		       SELECT 1 FROM appointments x
		       WHERE x.patient_id = p.id AND x.starts_at >= ? AND x.status <> 'cancelled')`
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+base+`)`, from, from).
		Scan(&section.Total); err != nil {
		return reportRecallSection{}, err
	}

	rows, err := s.db.QueryContext(ctx,
		base+` ORDER BY last_visit DESC, p.full_name, p.id LIMIT `+strconv.Itoa(reportRecallLimit),
		from, from)
	if err != nil {
		return reportRecallSection{}, err
	}
	defer rows.Close()

	end, err := time.Parse(time.RFC3339, to)
	if err != nil {
		return reportRecallSection{}, err
	}
	for rows.Next() {
		var (
			row      reportRecallRow
			lastSeen string
		)
		if err := rows.Scan(&row.PatientID, &row.Name, &row.Phone, &lastSeen); err != nil {
			return reportRecallSection{}, err
		}
		if seen, err := time.Parse(time.RFC3339, lastSeen); err == nil {
			row.LastVisit = seen.UTC().Format("2006-01-02")
			row.DaysSince = int64(end.Sub(seen) / (24 * time.Hour))
			if row.DaysSince < 0 {
				row.DaysSince = 0
			}
		} else {
			row.LastVisit = lastSeen
		}
		section.Patients = append(section.Patients, row)
	}
	return section, rows.Err()
}

// reportClinical cuenta atenciones, correcciones, firmadas y borradores creados
// en el período.
func (s *server) reportClinical(ctx context.Context, from, to string) (reportClinicalSection, error) {
	section := reportClinicalSection{Available: true}
	var encounters, corrections, signed, drafts sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN kind = 'encounter' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN kind = 'correction' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN signed_at IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN signed_at IS NULL THEN 1 ELSE 0 END), 0)
		FROM clinical_records
		WHERE created_at >= ? AND created_at < ?`, from, to).
		Scan(&section.Total, &encounters, &corrections, &signed, &drafts)
	if err != nil {
		return reportClinicalSection{}, err
	}
	section.Encounters = encounters.Int64
	section.Corrections = corrections.Int64
	section.Signed = signed.Int64
	section.Drafts = drafts.Int64
	return section, nil
}

// reportStorage informa el tamaño de la base y de los respaldos. Los archivos se
// leen del disco: la base no sabe cuánto ocupan sus copias.
func (s *server) reportStorage(ctx context.Context) (reportStorageSection, error) {
	section := reportStorageSection{Available: true}
	var pages, pageSize sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err == nil {
		if err := s.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err == nil {
			section.DatabaseBytes = pages.Int64 * pageSize.Int64
		}
	}

	if s.opts.Backup == nil {
		return section, nil
	}
	entries, err := os.ReadDir(s.opts.Backup.BackupsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return section, nil
		}
		return reportStorageSection{}, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "backup_") || !strings.HasSuffix(name, ".zip") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		section.Backups++
		section.BackupBytes += info.Size()
		if section.LastBackupAt == "" || info.ModTime().UTC().Format(time.RFC3339) > section.LastBackupAt {
			section.LastBackupAt = info.ModTime().UTC().Format(time.RFC3339)
		}
	}
	return section, nil
}

// writeReportCSV escribe la sección pedida. Las columnas son estables: la
// planilla se puede volver a generar y comparar sin adivinar el formato.
func writeReportCSV(writer *csv.Writer, kind string, payload reportPayload) {
	switch kind {
	case "patients":
		_ = writer.Write([]string{"especialidad", "etiqueta", "pacientes", "citas", "canceladas"})
		for _, row := range payload.Patients.BySpecialty {
			code, label := row.Code, row.Label
			if code == "" {
				code, label = "sin_especialidad", "Sin especialidad"
			}
			_ = writer.Write([]string{
				code,
				label,
				strconv.FormatInt(row.Patients, 10),
				strconv.FormatInt(row.Appointments, 10),
				strconv.FormatInt(row.Cancelled, 10),
			})
		}
	case "appointments":
		_ = writer.Write([]string{"estado", "citas"})
		for _, status := range []string{"scheduled", "arrived", "completed", "no_show", "cancelled"} {
			_ = writer.Write([]string{status, strconv.FormatInt(payload.Appointments.ByStatus[status], 10)})
		}
	case "agenda":
		// Cada fila llena solo las columnas que le corresponden: el dueño filtra
		// por la primera para quedarse con un desglose a la vez.
		_ = writer.Write([]string{"seccion", "clave", "etiqueta", "citas", "canceladas", "inasistencias"})
		for _, row := range payload.Appointments.ByProfessional {
			_ = writer.Write([]string{
				"profesional",
				strconv.FormatInt(row.UserID, 10),
				row.Name,
				strconv.FormatInt(row.Total, 10),
				strconv.FormatInt(row.Cancelled, 10),
				strconv.FormatInt(row.NoShow, 10),
			})
		}
		for _, row := range payload.Appointments.CancelledByReason {
			_ = writer.Write([]string{"motivo_cancelacion", row.Code, row.Label, "", strconv.FormatInt(row.Count, 10), ""})
		}
		for _, row := range payload.Appointments.NoShowByReason {
			_ = writer.Write([]string{"motivo_inasistencia", row.Code, row.Label, "", "", strconv.FormatInt(row.Count, 10)})
		}
		for _, row := range payload.Appointments.CancelledByUser {
			_ = writer.Write([]string{
				"quien_cancelo",
				strconv.FormatInt(row.UserID, 10),
				row.Name,
				"",
				strconv.FormatInt(row.Count, 10),
				"",
			})
		}
	case "recall":
		_ = writer.Write([]string{"paciente", "telefono", "ultima_atencion", "dias_sin_volver"})
		for _, row := range payload.Recall.Patients {
			_ = writer.Write([]string{row.Name, row.Phone, row.LastVisit, strconv.FormatInt(row.DaysSince, 10)})
		}
	case "clinical":
		_ = writer.Write([]string{"atenciones", "correcciones", "firmadas", "borradores"})
		_ = writer.Write([]string{
			strconv.FormatInt(payload.Clinical.Encounters, 10),
			strconv.FormatInt(payload.Clinical.Corrections, 10),
			strconv.FormatInt(payload.Clinical.Signed, 10),
			strconv.FormatInt(payload.Clinical.Drafts, 10),
		})
	case "storage":
		_ = writer.Write([]string{"metrica", "valor"})
		_ = writer.Write([]string{"bytes_base_de_datos", strconv.FormatInt(payload.Storage.DatabaseBytes, 10)})
		_ = writer.Write([]string{"respaldos", strconv.FormatInt(payload.Storage.Backups, 10)})
		_ = writer.Write([]string{"bytes_respaldos", strconv.FormatInt(payload.Storage.BackupBytes, 10)})
		_ = writer.Write([]string{"ultimo_respaldo", payload.Storage.LastBackupAt})
	}
}
