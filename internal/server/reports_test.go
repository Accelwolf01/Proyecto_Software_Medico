package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// diaDeReporte devuelve el inicio del día UTC actual y el rango que lo cubre.
// Las citas y las atenciones se crean dentro de ese día para que el reporte no
// dependa de la fecha en que se ejecutan las pruebas.
func diaDeReporte() (time.Time, string, string) {
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return day, day.Format(time.RFC3339), day.Add(24 * time.Hour).Format(time.RFC3339)
}

// TestReportsRequireReportsRead: la pantalla y la exportación comparten el
// permiso reports.read. Sin él, la ruta responde 403 aunque se conozca la URL.
func TestReportsRequireReportsRead(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	roleID := h.createRole(t, admin, "Solo pacientes", "", []string{"patients.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-1", roleID)
	lector := h.login(t, "lector", "Clave-Segura-1")

	_, from, to := diaDeReporte()
	paths := []string{
		"/api/reports/summary?from=" + from + "&to=" + to,
		"/api/reports/export?type=patients&from=" + from + "&to=" + to,
	}
	for _, path := range paths {
		rec := h.request(t, http.MethodGet, path, "", lector)
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s sin reports.read: código = %d, se esperaba %d", path, rec.Code, http.StatusForbidden)
		}
	}
}

// TestReportSummaryAggregatesPeriodData recorre el reporte completo: padrón,
// citas por estado, historia clínica y almacenamiento, con el mismo rango.
func TestReportSummaryAggregatesPeriodData(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	day, from, to := diaDeReporte()

	// La agenda exige un bloque abierto para el día que se agenda.
	open := h.request(t, http.MethodPost, "/api/appointments/availability",
		`{"starts_at":"`+day.Format(time.RFC3339)+`","ends_at":"`+day.Add(24*time.Hour).Format(time.RFC3339)+`"}`, admin)
	if open.Code != http.StatusCreated {
		t.Fatalf("habilitar agenda: código = %d (%s)", open.Code, open.Body.String())
	}

	ana := idFrom(t, h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana Reportes"}`, admin), "patient")
	idFrom(t, h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Carlos Reportes"}`, admin), "patient")

	agendar := func(hora int, specialty string) int64 {
		start := day.Add(time.Duration(hora) * time.Hour).Format(time.RFC3339)
		end := day.Add(time.Duration(hora)*time.Hour + 30*time.Minute).Format(time.RFC3339)
		rec := h.request(t, http.MethodPost, "/api/appointments",
			`{"patient_id":`+itoa(ana)+`,"professional_id":`+itoa(adminID)+
				`,"starts_at":"`+start+`","ends_at":"`+end+`","specialty_code":"`+specialty+`"}`, admin)
		if rec.Code != http.StatusCreated {
			t.Fatalf("crear cita: código = %d (%s)", rec.Code, rec.Body.String())
		}
		return idFrom(t, rec, "appointment")
	}

	agendar(10, "medicine")
	llego := agendar(11, "medicine")
	cancelada := agendar(12, "dentistry")

	if rec := h.request(t, http.MethodPost, "/api/appointments/"+itoa(llego)+"/arrive", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("registrar llegada: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodPost, "/api/appointments/"+itoa(cancelada)+"/cancel",
		`{"reason_code":"paciente_no_puede"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("cancelar cita: código = %d (%s)", rec.Code, rec.Body.String())
	}

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(ana)+"/clinical/records",
		`{"content":"Consulta de control"}`, admin)
	if record.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", record.Code, record.Body.String())
	}
	recordID := idFrom(t, record, "record")
	if rec := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/sign", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("firmar atención: código = %d (%s)", rec.Code, rec.Body.String())
	}

	rec := h.request(t, http.MethodGet, "/api/reports/summary?from="+from+"&to="+to, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("resumen de reportes: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)

	pacientes, _ := body["patients"].(map[string]any)
	if pacientes["available"] != true {
		t.Errorf("pacientes.available = %v, se esperaba true para el superadministrador", pacientes["available"])
	}
	if pacientes["total"] != float64(2) || pacientes["created"] != float64(2) {
		t.Errorf("pacientes = %v, se esperaban 2 en total y 2 nuevos", pacientes)
	}
	filas, _ := pacientes["by_specialty"].([]any)
	if len(filas) != 2 {
		t.Fatalf("filas por especialidad = %d, se esperaban 2 (%s)", len(filas), rec.Body.String())
	}

	citas, _ := body["appointments"].(map[string]any)
	if citas["total"] != float64(3) {
		t.Errorf("citas totales = %v, se esperaban 3", citas["total"])
	}
	porEstado, _ := citas["by_status"].(map[string]any)
	for estado, esperado := range map[string]float64{"scheduled": 1, "arrived": 1, "cancelled": 1, "completed": 0, "no_show": 0} {
		if porEstado[estado] != esperado {
			t.Errorf("citas %s = %v, se esperaba %v", estado, porEstado[estado], esperado)
		}
	}

	clinica, _ := body["clinical"].(map[string]any)
	if clinica["total"] != float64(1) || clinica["signed"] != float64(1) || clinica["drafts"] != float64(0) {
		t.Errorf("historia clínica = %v, se esperaba 1 firmada sin borradores", clinica)
	}

	almacenamiento, _ := body["storage"].(map[string]any)
	if size, _ := almacenamiento["database_bytes"].(float64); size <= 0 {
		t.Errorf("bytes de la base = %v, se esperaba un valor positivo", almacenamiento["database_bytes"])
	}
}

// TestReportExportWritesCSV: la exportación entrega un CSV con encabezados y la
// fila de la especialidad del período.
func TestReportExportWritesCSV(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	day, from, to := diaDeReporte()

	if rec := h.request(t, http.MethodPost, "/api/appointments/availability",
		`{"starts_at":"`+day.Format(time.RFC3339)+`","ends_at":"`+day.Add(24*time.Hour).Format(time.RFC3339)+`"}`, admin); rec.Code != http.StatusCreated {
		t.Fatalf("habilitar agenda: código = %d (%s)", rec.Code, rec.Body.String())
	}
	patient := idFrom(t, h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente CSV"}`, admin), "patient")
	start := day.Add(9 * time.Hour).Format(time.RFC3339)
	end := day.Add(9*time.Hour + 30*time.Minute).Format(time.RFC3339)
	if rec := h.request(t, http.MethodPost, "/api/appointments",
		`{"patient_id":`+itoa(patient)+`,"professional_id":`+itoa(adminID)+
			`,"starts_at":"`+start+`","ends_at":"`+end+`","specialty_code":"medicine"}`, admin); rec.Code != http.StatusCreated {
		t.Fatalf("crear cita: código = %d (%s)", rec.Code, rec.Body.String())
	}

	rec := h.request(t, http.MethodGet, "/api/reports/export?type=patients&from="+from+"&to="+to, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("exportar reporte: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/csv") {
		t.Errorf("Content-Type = %q, se esperaba text/csv", contentType)
	}
	if disposition := rec.Header().Get("Content-Disposition"); !strings.Contains(disposition, "reporte-patients-") {
		t.Errorf("Content-Disposition = %q", disposition)
	}
	csv := rec.Body.String()
	if !strings.Contains(csv, "especialidad,etiqueta,pacientes,citas,canceladas") {
		t.Errorf("faltan los encabezados del CSV: %s", csv)
	}
	if !strings.Contains(csv, "medicine") {
		t.Errorf("falta la especialidad del período: %s", csv)
	}
}

// TestReportSectionsRespectUnderlyingPermissions: cada sección exige el permiso
// de la pantalla que la alimenta. Con solo pacientes y citas, la historia
// clínica y el almacenamiento quedan ocultos y no se pueden exportar (T10.4).
func TestReportSectionsRespectUnderlyingPermissions(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	rol := h.createRole(t, admin, "Reportes de agenda", "",
		[]string{"reports.read", "patients.read", "appointments.read"})
	h.createUser(t, admin, "agenda", "Clave-Segura-1", rol)
	sesion := h.login(t, "agenda", "Clave-Segura-1")

	_, from, to := diaDeReporte()
	rec := h.request(t, http.MethodGet, "/api/reports/summary?from="+from+"&to="+to, "", sesion)
	if rec.Code != http.StatusOK {
		t.Fatalf("resumen de reportes: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	esperado := map[string]bool{"patients": true, "appointments": true, "clinical": false, "storage": false}
	for seccion, disponible := range esperado {
		bloque, _ := body[seccion].(map[string]any)
		if bloque["available"] != disponible {
			t.Errorf("%s.available = %v, se esperaba %v", seccion, bloque["available"], disponible)
		}
	}

	if rec := h.request(t, http.MethodGet, "/api/reports/export?type=patients&from="+from+"&to="+to, "", sesion); rec.Code != http.StatusOK {
		t.Errorf("exportar pacientes: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/reports/export?type=clinical&from="+from+"&to="+to, "", sesion); rec.Code != http.StatusForbidden {
		t.Errorf("exportar historia clínica sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestReportAgendaDetailByProfessionalReasonAndActor cubre T10.2 y T10.6: el
// reporte de agenda se desglosa por profesional, por motivo de cancelación, por
// quién canceló y por motivo de inasistencia, siempre dentro del período.
func TestReportAgendaDetailByProfessionalReasonAndActor(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	day, from, to := diaDeReporte()

	// Cada profesional habilita su propia agenda; por eso la segunda cuenta
	// inicia sesión en lugar de que el administrador abra el bloque por ella.
	habilitarDia := func(cookie *http.Cookie) {
		t.Helper()
		rec := h.request(t, http.MethodPost, "/api/appointments/availability",
			`{"starts_at":"`+day.Format(time.RFC3339)+`","ends_at":"`+day.Add(24*time.Hour).Format(time.RFC3339)+`"}`, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("habilitar agenda: código = %d (%s)", rec.Code, rec.Body.String())
		}
	}
	habilitarDia(admin)

	rol := h.createRole(t, admin, "Odontología", "", []string{"appointments.read", "appointments.availability"})
	doctoraID := h.createUser(t, admin, "doctora", "Clave-Segura-1", rol)
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(doctoraID)+"/specialties",
		`{"codes":["dentistry"]}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("asignar especialidad a la doctora: código = %d (%s)", rec.Code, rec.Body.String())
	}
	habilitarDia(h.login(t, "doctora", "Clave-Segura-1"))

	paciente := idFrom(t, h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente Detalle"}`, admin), "patient")

	agendar := func(hora int, profesional int64, specialty string) int64 {
		t.Helper()
		start := day.Add(time.Duration(hora) * time.Hour).Format(time.RFC3339)
		end := day.Add(time.Duration(hora)*time.Hour + 30*time.Minute).Format(time.RFC3339)
		rec := h.request(t, http.MethodPost, "/api/appointments",
			`{"patient_id":`+itoa(paciente)+`,"professional_id":`+itoa(profesional)+
				`,"starts_at":"`+start+`","ends_at":"`+end+`","specialty_code":"`+specialty+`"}`, admin)
		if rec.Code != http.StatusCreated {
			t.Fatalf("crear cita de las %d:00: código = %d (%s)", hora, rec.Code, rec.Body.String())
		}
		return idFrom(t, rec, "appointment")
	}

	canceladaDelMedico := agendar(9, adminID, "medicine")
	canceladaDeLaDoctora := agendar(10, doctoraID, "dentistry")
	ausente := agendar(11, adminID, "medicine")
	llego := agendar(12, doctoraID, "dentistry")

	cambiar := func(id int64, accion, cuerpo string) {
		t.Helper()
		if rec := h.request(t, http.MethodPost, "/api/appointments/"+itoa(id)+"/"+accion, cuerpo, admin); rec.Code != http.StatusOK {
			t.Fatalf("%s sobre la cita %d: código = %d (%s)", accion, id, rec.Code, rec.Body.String())
		}
	}
	cambiar(canceladaDelMedico, "cancel", `{"reason_code":"paciente_no_puede"}`)
	cambiar(canceladaDeLaDoctora, "cancel", `{"reason_code":"profesional_no_disponible"}`)
	cambiar(ausente, "no-show", `{"reason_code":"no_asistio"}`)
	cambiar(llego, "arrive", "")

	rec := h.request(t, http.MethodGet, "/api/reports/summary?from="+from+"&to="+to, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("resumen de reportes: código = %d (%s)", rec.Code, rec.Body.String())
	}
	citas, _ := decodeMap(t, rec)["appointments"].(map[string]any)

	porProfesional, _ := citas["by_professional"].([]any)
	if len(porProfesional) != 2 {
		t.Fatalf("filas por profesional = %d, se esperaban 2 (%s)", len(porProfesional), rec.Body.String())
	}
	esperado := map[float64]map[string]float64{
		float64(adminID):   {"total": 2, "cancelled": 1, "no_show": 1, "arrived": 0},
		float64(doctoraID): {"total": 2, "cancelled": 1, "no_show": 0, "arrived": 1},
	}
	for _, fila := range porProfesional {
		item, _ := fila.(map[string]any)
		id, _ := item["user_id"].(float64)
		cuenta, existe := esperado[id]
		if !existe {
			t.Errorf("profesional inesperado en el reporte: %v", item)
			continue
		}
		for campo, valor := range cuenta {
			if item[campo] != valor {
				t.Errorf("profesional %v, %s = %v, se esperaba %v", id, campo, item[campo], valor)
			}
		}
		if nombre, _ := item["name"].(string); nombre == "" {
			t.Errorf("profesional %v sin nombre: %v", id, item)
		}
	}

	porMotivo, _ := citas["cancelled_by_reason"].([]any)
	if len(porMotivo) != 2 {
		t.Fatalf("motivos de cancelación = %d, se esperaban 2 (%v)", len(porMotivo), porMotivo)
	}
	etiquetas := map[string]float64{}
	for _, fila := range porMotivo {
		item, _ := fila.(map[string]any)
		etiquetas[item["label"].(string)], _ = item["count"].(float64)
	}
	if etiquetas["El paciente no puede asistir"] != 1 {
		t.Errorf("cancelaciones por motivo = %v, se esperaba 1 de 'El paciente no puede asistir'", etiquetas)
	}
	if etiquetas["El profesional no está disponible"] != 1 {
		t.Errorf("cancelaciones por motivo = %v, se esperaba 1 de 'El profesional no está disponible'", etiquetas)
	}

	porUsuario, _ := citas["cancelled_by_user"].([]any)
	if len(porUsuario) != 1 {
		t.Fatalf("quién canceló = %d filas, se esperaba solo el administrador (%v)", len(porUsuario), porUsuario)
	}
	if item, _ := porUsuario[0].(map[string]any); item["count"] != float64(2) {
		t.Errorf("cancelaciones del administrador = %v, se esperaban 2", item["count"])
	}

	porMotivoAusencia, _ := citas["no_show_by_reason"].([]any)
	if len(porMotivoAusencia) != 1 {
		t.Fatalf("motivos de inasistencia = %d, se esperaba 1 (%v)", len(porMotivoAusencia), porMotivoAusencia)
	}
	if item, _ := porMotivoAusencia[0].(map[string]any); item["label"] != "No asistió sin aviso" || item["count"] != float64(1) {
		t.Errorf("inasistencias por motivo = %v, se esperaba 1 de 'No asistió sin aviso'", item)
	}

	export := h.request(t, http.MethodGet, "/api/reports/export?type=agenda&from="+from+"&to="+to, "", admin)
	if export.Code != http.StatusOK {
		t.Fatalf("exportar el desglose de agenda: código = %d (%s)", export.Code, export.Body.String())
	}
	csv := export.Body.String()
	for _, fragmento := range []string{
		"seccion,clave,etiqueta,citas,canceladas,inasistencias",
		"profesional,",
		"motivo_cancelacion,paciente_no_puede,El paciente no puede asistir",
		"motivo_inasistencia,no_asistio,No asistió sin aviso",
		"quien_cancelo,",
	} {
		if !strings.Contains(csv, fragmento) {
			t.Errorf("el CSV de agenda no contiene %q: %s", fragmento, csv)
		}
	}
}

// TestReportOverviewRecallAndPDF cubre T10.1, T10.3 y el PDF de T10.5: el
// tablero resume el período, la lista de recuperación trae a quien tenía turno
// y no volvió, y la exportación en PDF responde con un documento real.
func TestReportOverviewRecallAndPDF(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	day, from, to := diaDeReporte()
	ayer := day.Add(-24 * time.Hour)

	// La agenda se habilita para ayer y para hoy: el paciente que no volvió se
	// atendió ayer y no tiene nada agendado desde entonces.
	for _, tramo := range [][2]time.Time{{ayer, day}, {day, day.Add(24 * time.Hour)}} {
		rec := h.request(t, http.MethodPost, "/api/appointments/availability",
			`{"starts_at":"`+tramo[0].Format(time.RFC3339)+`","ends_at":"`+tramo[1].Format(time.RFC3339)+`"}`, admin)
		if rec.Code != http.StatusCreated {
			t.Fatalf("habilitar agenda: código = %d (%s)", rec.Code, rec.Body.String())
		}
	}

	paciente := func(nombre, telefono string) int64 {
		t.Helper()
		rec := h.request(t, http.MethodPost, "/api/patients",
			`{"full_name":"`+nombre+`","phone":"`+telefono+`"}`, admin)
		if rec.Code != http.StatusCreated {
			t.Fatalf("crear paciente: código = %d (%s)", rec.Code, rec.Body.String())
		}
		return idFrom(t, rec, "patient")
	}
	agendar := func(patientID int64, inicio time.Time) int64 {
		t.Helper()
		rec := h.request(t, http.MethodPost, "/api/appointments",
			`{"patient_id":`+itoa(patientID)+`,"professional_id":`+itoa(adminID)+
				`,"starts_at":"`+inicio.Format(time.RFC3339)+`","ends_at":"`+inicio.Add(30*time.Minute).Format(time.RFC3339)+`"}`,
			admin)
		if rec.Code != http.StatusCreated {
			t.Fatalf("crear cita: código = %d (%s)", rec.Code, rec.Body.String())
		}
		return idFrom(t, rec, "appointment")
	}
	atender := func(patientID, appointmentID int64) {
		t.Helper()
		if rec := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/arrive", "", admin); rec.Code != http.StatusOK {
			t.Fatalf("registrar llegada: código = %d (%s)", rec.Code, rec.Body.String())
		}
		record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
			`{"content":"Consulta del día"}`, admin)
		if record.Code != http.StatusCreated {
			t.Fatalf("crear atención: código = %d (%s)", record.Code, record.Body.String())
		}
		link := h.request(t, http.MethodPost, "/api/appointments/"+itoa(appointmentID)+"/link-encounter",
			`{"record_id":`+itoa(idFrom(t, record, "record"))+`}`, admin)
		if link.Code != http.StatusOK {
			t.Fatalf("enlazar atención: código = %d (%s)", link.Code, link.Body.String())
		}
	}

	vista := paciente("Ana Vista", "300 111 2233")
	atender(vista, agendar(vista, day.Add(9*time.Hour)))

	ausente := paciente("Beto Ausente", "300 444 5566")
	if rec := h.request(t, http.MethodPost,
		"/api/appointments/"+itoa(agendar(ausente, day.Add(10*time.Hour)))+"/no-show",
		`{"reason_code":"no_asistio"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("registrar inasistencia: código = %d (%s)", rec.Code, rec.Body.String())
	}

	cancelada := paciente("Carla Cancelada", "300 777 8899")
	if rec := h.request(t, http.MethodPost,
		"/api/appointments/"+itoa(agendar(cancelada, day.Add(11*time.Hour)))+"/cancel",
		`{"reason_code":"paciente_no_puede"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("cancelar la cita: código = %d (%s)", rec.Code, rec.Body.String())
	}

	// Se atendió ayer y no agendó nada desde entonces: es a quien hay que llamar.
	olvidado := paciente("Diego Olvidado", "300 123 4567")
	atender(olvidado, agendar(olvidado, ayer.Add(9*time.Hour)))

	rec := h.request(t, http.MethodGet, "/api/reports/summary?from="+from+"&to="+to, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("resumen de reportes: código = %d (%s)", rec.Code, rec.Body.String())
	}
	cuerpo := decodeMap(t, rec)

	tablero, _ := cuerpo["overview"].(map[string]any)
	if tablero == nil {
		t.Fatalf("el resumen no trae tablero: %v", cuerpo)
	}
	for campo, esperado := range map[string]float64{
		"patients_seen":  1,
		"appointments":   3,
		"completed":      1,
		"cancelled":      1,
		"no_show":        1,
		"cancelled_rate": 33.3,
		"no_show_rate":   33.3,
	} {
		if tablero[campo] != esperado {
			t.Errorf("tablero %s = %v, se esperaba %v", campo, tablero[campo], esperado)
		}
	}

	recuperacion, _ := cuerpo["recall"].(map[string]any)
	if recuperacion == nil {
		t.Fatalf("el resumen no trae la lista de recuperación: %v", cuerpo)
	}
	if recuperacion["total"] != float64(1) {
		t.Errorf("pacientes sin volver = %v, se esperaba 1 (%v)", recuperacion["total"], recuperacion)
	}
	llamados, _ := recuperacion["patients"].([]any)
	if len(llamados) != 1 {
		t.Fatalf("filas de recuperación = %d, se esperaba 1 (%v)", len(llamados), recuperacion)
	}
	primero, _ := llamados[0].(map[string]any)
	if primero["patient_id"] != float64(olvidado) {
		t.Errorf("patient_id = %v, se esperaba %d", primero["patient_id"], olvidado)
	}
	if primero["phone"] != "300 123 4567" {
		t.Errorf("teléfono = %v, se esperaba el del paciente", primero["phone"])
	}
	if primero["name"] != "Diego Olvidado" {
		t.Errorf("nombre = %v, se esperaba Diego Olvidado", primero["name"])
	}
	if primero["last_visit"] != ayer.Format("2006-01-02") {
		t.Errorf("última atención = %v, se esperaba %s", primero["last_visit"], ayer.Format("2006-01-02"))
	}
	if primero["days_since_last_visit"] != float64(1) {
		t.Errorf("días sin volver = %v, se esperaba 1", primero["days_since_last_visit"])
	}

	csvRecall := h.request(t, http.MethodGet, "/api/reports/export?type=recall&from="+from+"&to="+to, "", admin)
	if csvRecall.Code != http.StatusOK {
		t.Fatalf("exportar la lista de recuperación: código = %d (%s)", csvRecall.Code, csvRecall.Body.String())
	}
	for _, fragmento := range []string{"paciente,telefono,ultima_atencion,dias_sin_volver", "Diego Olvidado", "300 123 4567"} {
		if !strings.Contains(csvRecall.Body.String(), fragmento) {
			t.Errorf("el CSV de recuperación no contiene %q: %s", fragmento, csvRecall.Body.String())
		}
	}

	pdf := h.request(t, http.MethodGet, "/api/reports/export?type=patients&format=pdf&from="+from+"&to="+to, "", admin)
	if pdf.Code != http.StatusOK {
		t.Fatalf("exportar el reporte en PDF: código = %d (%s)", pdf.Code, pdf.Body.String())
	}
	if tipo := pdf.Header().Get("Content-Type"); tipo != "application/pdf" {
		t.Errorf("Content-Type = %q, se esperaba application/pdf", tipo)
	}
	if disposicion := pdf.Header().Get("Content-Disposition"); !strings.Contains(disposicion, ".pdf") {
		t.Errorf("Content-Disposition = %q, se esperaba un archivo .pdf", disposicion)
	}
	if !strings.HasPrefix(pdf.Body.String(), "%PDF-") {
		t.Errorf("el cuerpo no es un PDF: %q", pdf.Body.String()[:min(16, pdf.Body.Len())])
	}
	if pdf.Body.Len() < 800 {
		t.Errorf("el PDF pesa %d bytes, se esperaba un documento con contenido", pdf.Body.Len())
	}

	malFormato := h.request(t, http.MethodGet, "/api/reports/export?type=patients&format=docx&from="+from+"&to="+to, "", admin)
	if malFormato.Code != http.StatusUnprocessableEntity {
		t.Errorf("formato inválido: código = %d, se esperaba %d", malFormato.Code, http.StatusUnprocessableEntity)
	}
}

// TestReportRejectsInvalidInput: el rango y el tipo se validan antes de tocar
// la base, con el mismo criterio que la agenda.
func TestReportRejectsInvalidInput(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	_, from, to := diaDeReporte()

	casos := []struct {
		path string
		want int
	}{
		{"/api/reports/summary", http.StatusUnprocessableEntity},
		{"/api/reports/summary?from=" + to + "&to=" + from, http.StatusUnprocessableEntity},
		{"/api/reports/export?type=inventado&from=" + from + "&to=" + to, http.StatusUnprocessableEntity},
	}
	for _, caso := range casos {
		rec := h.request(t, http.MethodGet, caso.path, "", admin)
		if rec.Code != caso.want {
			t.Errorf("GET %s: código = %d, se esperaba %d (%s)", caso.path, rec.Code, caso.want, rec.Body.String())
		}
	}
}
