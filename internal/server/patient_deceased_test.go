package server_test

import (
	"net/http"
	"testing"
)

// TestMarkPatientDeceasedViaAPI registra el fallecimiento, lo deja en la ficha
// y no permite marcarlo dos veces.
func TestMarkPatientDeceasedViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	created := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Juana Pérez","document_type":"CC","document_number":"10203040"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", created.Code, created.Body.String())
	}
	patientID := idFrom(t, created, "patient")

	body := `{"date":"2026-03-01","reason":"Certificado de defunción 1234"}`
	marked := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/deceased", body, admin)
	if marked.Code != http.StatusOK {
		t.Fatalf("marcar el fallecimiento: código = %d (%s)", marked.Code, marked.Body.String())
	}
	patient, _ := decodeMap(t, marked)["patient"].(map[string]any)
	if patient["deceased"] != true || patient["deceased_at"] != "2026-03-01" {
		t.Errorf("fallecimiento inesperado: %+v", patient)
	}
	if patient["deceased_reason"] != "Certificado de defunción 1234" {
		t.Errorf("motivo inesperado: %v", patient["deceased_reason"])
	}

	fetched := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID), "", admin)
	read, _ := decodeMap(t, fetched)["patient"].(map[string]any)
	if read["deceased"] != true {
		t.Errorf("la ficha no conserva el fallecimiento: %+v", read)
	}

	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/deceased", body, admin); rec.Code != http.StatusConflict {
		t.Errorf("marcar dos veces: código = %d, se esperaba %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/deceased",
		`{"date":"2026-03-01"}`, admin); rec.Code != http.StatusConflict {
		t.Errorf("sin motivo sobre una ficha ya marcada: código = %d, se esperaba %d", rec.Code, http.StatusConflict)
	}
}

// TestMarkPatientDeceasedRequiresCapability es la prueba negativa: la secretaría
// tiene patients.read y patients.update, pero marcar el fallecimiento habilita el
// acceso de los causahabientes a la historia clínica, así que exige su capacidad.
func TestMarkPatientDeceasedRequiresCapability(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	created := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Juana Pérez","document_type":"CC","document_number":"10203040"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", created.Code, created.Body.String())
	}
	patientID := idFrom(t, created, "patient")

	role := h.request(t, http.MethodPost, "/api/roles",
		`{"name":"Secretaría de prueba","preset_key":"secretary"}`, admin)
	if role.Code != http.StatusCreated {
		t.Fatalf("crear rol: código = %d (%s)", role.Code, role.Body.String())
	}
	roleBody, _ := decodeMap(t, role)["role"].(map[string]any)
	roleID := int64(roleBody["id"].(float64))

	user := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3","role_id":`+itoa(roleID)+`}`, admin)
	if user.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", user.Code, user.Body.String())
	}
	secretaria := h.login(t, "recepcion", "Clave-Segura-3")

	// Con patients.read la ficha sí se abre: lo que falta es la capacidad.
	if rec := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID), "", secretaria); rec.Code != http.StatusOK {
		t.Fatalf("leer la ficha: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/deceased",
		`{"date":"2026-03-01","reason":"Certificado"}`, secretaria); rec.Code != http.StatusForbidden {
		t.Fatalf("marcar sin permiso: código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}
