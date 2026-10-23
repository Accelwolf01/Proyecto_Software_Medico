package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestPatientLifecycleViaAPI cubre alta, consulta y búsqueda de pacientes.
func TestPatientLifecycleViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana María Ríos","document_type":"CC","document_number":"10203040","phone":"300 555 0000"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	id := int64(patient["id"].(float64))

	get := h.request(t, http.MethodGet, "/api/patients/"+itoa(id), "", cookie)
	if get.Code != http.StatusOK {
		t.Fatalf("leer paciente: código = %d (%s)", get.Code, get.Body.String())
	}

	search := h.request(t, http.MethodGet, "/api/patients?q=10203040", "", cookie)
	if search.Code != http.StatusOK {
		t.Fatalf("buscar paciente: código = %d (%s)", search.Code, search.Body.String())
	}
	body := decodeMap(t, search)
	if body["count"].(float64) != 1 {
		t.Errorf("la búsqueda por documento devolvió %v resultados", body["count"])
	}
}

// TestPatientContactDataCanChangeLater cubre el caso real del consultorio: el
// paciente se registra con un teléfono y una dirección, y meses después los
// cambia. La ficha administrativa se edita sin perder el resto de los datos.
func TestPatientContactDataCanChangeLater(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana María Ríos","document_type":"CC","document_number":"10203040","phone":"300 555 0000","address":"Calle 10 # 5-20"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	id := int64(patient["id"].(float64))

	update := h.request(t, http.MethodPut, "/api/patients/"+itoa(id),
		`{"full_name":"Ana María Ríos","document_type":"CC","document_number":"10203040","phone":"310 444 1111","address":"Carrera 7 # 22-11"}`, cookie)
	if update.Code != http.StatusOK {
		t.Fatalf("editar paciente: código = %d (%s)", update.Code, update.Body.String())
	}

	get := h.request(t, http.MethodGet, "/api/patients/"+itoa(id), "", cookie)
	if get.Code != http.StatusOK {
		t.Fatalf("releer paciente: código = %d (%s)", get.Code, get.Body.String())
	}
	updated, _ := decodeMap(t, get)["patient"].(map[string]any)

	if updated["phone"] != "310 444 1111" {
		t.Errorf("teléfono = %v, se esperaba el número nuevo", updated["phone"])
	}
	if updated["address"] != "Carrera 7 # 22-11" {
		t.Errorf("dirección = %v, se esperaba la dirección nueva", updated["address"])
	}
	if updated["document_number"] != "10203040" {
		t.Errorf("el documento cambió sin pedirlo: %v", updated["document_number"])
	}
}

// TestPatientEndpointsRequirePermission es la prueba negativa obligatoria: un
// usuario sin el permiso de pacientes recibe 403 al llamar la API directamente.
func TestPatientEndpointsRequirePermission(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}
	userCookie := h.login(t, "recepcion", "Clave-Segura-3")

	if rec := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"X"}`, userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("crear paciente sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodGet, "/api/patients", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("listar pacientes sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestFieldLifecyclePreservesPatientValue es el demostrable de la fase visto
// desde la API: agregar un campo, usarlo, deshabilitarlo y comprobar que el dato
// sobrevive.
func TestFieldLifecyclePreservesPatientValue(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	createField := h.request(t, http.MethodPost, "/api/catalog/fields",
		`{"key":"segundo_telefono","label":"Segundo teléfono","type":"phone"}`, cookie)
	if createField.Code != http.StatusCreated {
		t.Fatalf("crear campo: código = %d (%s)", createField.Code, createField.Body.String())
	}
	field, _ := decodeMap(t, createField)["field"].(map[string]any)
	fieldID := int64(field["id"].(float64))

	createPatient := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Ana Ríos","field_values":{"segundo_telefono":"300 555 0000"}}`, cookie)
	if createPatient.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", createPatient.Code, createPatient.Body.String())
	}
	patient, _ := decodeMap(t, createPatient)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	disable := h.request(t, http.MethodPost, "/api/catalog/fields/"+itoa(fieldID)+"/disable", "", cookie)
	if disable.Code != http.StatusOK {
		t.Fatalf("deshabilitar campo: código = %d (%s)", disable.Code, disable.Body.String())
	}

	// La ficha se edita con los campos vigentes: el campo deshabilitado ya no se ofrece.
	update := h.request(t, http.MethodPut, "/api/patients/"+itoa(patientID),
		`{"full_name":"Ana Ríos","phone":"301 000 0000","field_values":{}}`, cookie)
	if update.Code != http.StatusOK {
		t.Fatalf("editar paciente: código = %d (%s)", update.Code, update.Body.String())
	}

	get := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID), "", cookie)
	if get.Code != http.StatusOK {
		t.Fatalf("leer paciente: código = %d (%s)", get.Code, get.Body.String())
	}
	got, _ := decodeMap(t, get)["patient"].(map[string]any)
	values, _ := got["field_values"].(map[string]any)
	if values["segundo_telefono"] != "300 555 0000" {
		t.Errorf("el valor del campo deshabilitado se perdió: %+v", values)
	}
}

func TestAuthorizationRecordedAndRevokedViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana Ríos"}`, cookie)
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/data-authorizations",
		`{"policy_version":"v1","policy_text":"Autorizo el tratamiento de mis datos.","medium":"en_pantalla","accepted_on":"2026-10-17"}`, cookie)
	if record.Code != http.StatusCreated {
		t.Fatalf("registrar autorización: código = %d (%s)", record.Code, record.Body.String())
	}
	auth, _ := decodeMap(t, record)["data_authorization"].(map[string]any)
	authID := int64(auth["id"].(float64))

	// La autorización registrada es inmutable en la base.
	if _, err := h.db.ExecContext(t.Context(), "DELETE FROM data_authorizations WHERE id = ?", authID); err == nil {
		t.Error("se pudo borrar una autorización registrada")
	}

	revoke := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/data-authorizations/"+itoa(authID)+"/revoke",
		`{"reason":"El titular retiró el consentimiento."}`, cookie)
	if revoke.Code != http.StatusOK {
		t.Fatalf("revocar autorización: código = %d (%s)", revoke.Code, revoke.Body.String())
	}

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/authorizations", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar autorizaciones: código = %d (%s)", list.Code, list.Body.String())
	}
	body := decodeMap(t, list)
	items, _ := body["data_authorizations"].([]any)
	if len(items) != 1 {
		t.Fatalf("se esperaba 1 autorización, se obtuvieron %d", len(items))
	}
	first, _ := items[0].(map[string]any)
	if first["revoked"] != true {
		t.Errorf("la autorización no figura como revocada: %+v", first)
	}
}

func TestCatalogSpecialtiesAndImportViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	enable := h.request(t, http.MethodPost, "/api/catalog/specialties/dentistry/enable", "", cookie)
	if enable.Code != http.StatusOK {
		t.Fatalf("activar especialidad: código = %d (%s)", enable.Code, enable.Body.String())
	}
	list := h.request(t, http.MethodGet, "/api/catalog/specialties", "", cookie)
	var body map[string]any
	if err := json.Unmarshal(list.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta inválida: %v", err)
	}

	preview := h.request(t, http.MethodPost, "/api/patients/import/preview",
		`{"content":"nombre;documento\nAna Ríos;10203040\nCarlos Pérez;55667788\n"}`, cookie)
	if preview.Code != http.StatusOK {
		t.Fatalf("previsualizar: código = %d (%s)", preview.Code, preview.Body.String())
	}
	previewed := decodeMap(t, preview)
	if previewed["ready"].(float64) != 2 {
		t.Errorf("se esperaban 2 filas listas, se obtuvieron %v", previewed["ready"])
	}

	confirm := h.request(t, http.MethodPost, "/api/patients/import/confirm",
		`{"rows":[{"full_name":"Ana Ríos","document_number":"10203040","field_values":{},"problems":[]}]}`, cookie)
	if confirm.Code != http.StatusOK {
		t.Fatalf("confirmar: código = %d (%s)", confirm.Code, confirm.Body.String())
	}
	if decodeMap(t, confirm)["created"].(float64) != 1 {
		t.Errorf("no se creó el paciente importado: %s", confirm.Body.String())
	}
}
