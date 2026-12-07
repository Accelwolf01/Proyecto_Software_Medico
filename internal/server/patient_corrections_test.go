package server_test

import (
	"net/http"
	"testing"
)

// TestAdministrativeCorrectionRoundTrip cubre el ciclo completo por HTTP:
// registrar una corrección administrativa solicitud del titular y volver a
// listarla, comprobando el antes/después, su rótulo y la ficha refrescada.
func TestAdministrativeCorrectionRoundTrip(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana María Ríos","document_type":"CC","document_number":"10203040","phone":"300 555 0000"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	id := int64(patient["id"].(float64))

	correct := h.request(t, http.MethodPost, "/api/patients/"+itoa(id)+"/administrative-corrections",
		`{"requested_by":"titular","reason":"el número cambió","changes":{"phone":"301 111 2222"}}`, cookie)
	if correct.Code != http.StatusCreated {
		t.Fatalf("corregir: código = %d (%s)", correct.Code, correct.Body.String())
	}
	body := decodeMap(t, correct)
	correction, _ := body["correction"].(map[string]any)
	changes, _ := correction["changes"].([]any)
	if len(changes) != 1 {
		t.Fatalf("se esperaba 1 cambio, se obtuvieron %d (%+v)", len(changes), correction)
	}
	change, _ := changes[0].(map[string]any)
	if change["before"] != "300 555 0000" || change["after"] != "301 111 2222" {
		t.Errorf("antes/después inesperados: %+v", change)
	}
	if change["field_key"] != "phone" || change["field_label"] != "Teléfono" {
		t.Errorf("clave/rótulo inesperados: %+v", change)
	}

	refreshed, _ := body["patient"].(map[string]any)
	if refreshed["phone"] != "301 111 2222" {
		t.Errorf("la ficha no refleja la corrección: %+v", refreshed)
	}

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(id)+"/administrative-corrections", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar correcciones: código = %d (%s)", list.Code, list.Body.String())
	}
	items, _ := decodeMap(t, list)["corrections"].([]any)
	if len(items) != 1 {
		t.Fatalf("se esperaba 1 corrección, se obtuvieron %d", len(items))
	}
}

// TestAdministrativeCorrectionRequiresCapability es la prueba negativa
// obligatoria: un usuario con patients.read (rol de secretaría) puede leer el
// historial de correcciones, pero sin la capacidad de corrección administrativa
// registrar una corrección responde 403.
func TestAdministrativeCorrectionRequiresCapability(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana Ríos","document_type":"CC","document_number":"5555"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	id := int64(patient["id"].(float64))

	role := h.request(t, http.MethodPost, "/api/roles",
		`{"name":"Secretaría de prueba","preset_key":"secretary"}`, adminCookie)
	if role.Code != http.StatusCreated {
		t.Fatalf("crear rol: código = %d (%s)", role.Code, role.Body.String())
	}
	roleBody, _ := decodeMap(t, role)["role"].(map[string]any)
	roleID := int64(roleBody["id"].(float64))

	user := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3","role_id":`+itoa(roleID)+`}`, adminCookie)
	if user.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", user.Code, user.Body.String())
	}
	secretaria := h.login(t, "recepcion", "Clave-Segura-3")

	// El rol tiene patients.read: leer el historial sí funciona, y eso prueba que
	// lo que falta para registrar es la capacidad de corrección administrativa.
	if rec := h.request(t, http.MethodGet, "/api/patients/"+itoa(id)+"/administrative-corrections", "", secretaria); rec.Code != http.StatusOK {
		t.Fatalf("leer correcciones con patients.read: código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(id)+"/administrative-corrections",
		`{"requested_by":"titular","reason":"cambio","changes":{"phone":"300 000 0000"}}`, secretaria); rec.Code != http.StatusForbidden {
		t.Fatalf("corregir sin permiso: código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

// TestAdministrativeCorrectionRefusesUnchangedValue: corregir un dato al mismo
// valor que ya tiene no es una corrección y se rechaza con conflicto.
func TestAdministrativeCorrectionRefusesUnchangedValue(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana Ríos","phone":"300 555 0000"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	id := int64(patient["id"].(float64))

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(id)+"/administrative-corrections",
		`{"requested_by":"titular","reason":"sin cambio","changes":{"phone":"300 555 0000"}}`, cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("corregir al mismo valor: código = %d, se esperaba %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

// TestAdministrativeCorrectionRejectsUnknownPatient: corregir un paciente que no
// existe responde 404.
func TestAdministrativeCorrectionRejectsUnknownPatient(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodPost, "/api/patients/9999/administrative-corrections",
		`{"requested_by":"titular","reason":"cambio","changes":{"phone":"300 000 0000"}}`, cookie)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("paciente inexistente: código = %d, se esperaba %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}
