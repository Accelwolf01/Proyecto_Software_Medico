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
