package server_test

import (
	"net/http"
	"testing"
)

// contieneID informa si la lista de objetos JSON incluye un objeto con el
// identificador indicado.
func contieneID(items any, id int64) bool {
	list, _ := items.([]any)
	for _, item := range list {
		entry, _ := item.(map[string]any)
		if got, ok := entry["id"].(float64); ok && int64(got) == id {
			return true
		}
	}
	return false
}

// TestPatientAllergyRoundTripViaAPI cubre registrar, listar y resolver una
// alergia: la resolución la quita de las vigentes sin borrarla del historial.
func TestPatientAllergyRoundTripViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana María Ríos"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies",
		`{"substance":"Penicilina","reaction":"Anafilaxia","notes":"Confirmada en 2020"}`, cookie)
	if record.Code != http.StatusCreated {
		t.Fatalf("registrar alergia: código = %d (%s)", record.Code, record.Body.String())
	}
	allergy, _ := decodeMap(t, record)["allergy"].(map[string]any)
	allergyID := int64(allergy["id"].(float64))

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/allergies", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar alergias: código = %d (%s)", list.Code, list.Body.String())
	}
	body := decodeMap(t, list)
	if !contieneID(body["allergies"], allergyID) {
		t.Errorf("la alergia no aparece en el historial completo: %v", body["allergies"])
	}
	if !contieneID(body["current_allergies"], allergyID) {
		t.Errorf("la alergia vigente no aparece en current_allergies: %v", body["current_allergies"])
	}

	resolve := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies/"+itoa(allergyID)+"/resolve",
		`{"reason":"Se descartó tras estudio alergológico"}`, cookie)
	if resolve.Code != http.StatusOK {
		t.Fatalf("resolver alergia: código = %d (%s)", resolve.Code, resolve.Body.String())
	}
	if got := decodeMap(t, resolve)["resolved"]; got != true {
		t.Errorf("resolved = %v, se esperaba true", got)
	}

	after := decodeMap(t, h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/allergies", "", cookie))
	if !contieneID(after["allergies"], allergyID) {
		t.Errorf("la alergia resuelta desapareció del historial completo: %v", after["allergies"])
	}
	if contieneID(after["current_allergies"], allergyID) {
		t.Errorf("la alergia resuelta sigue en current_allergies: %v", after["current_allergies"])
	}
}

// TestPatientHistoryRoundTripViaAPI cubre registrar, listar y resolver un
// antecedente personal con la misma mecánica que las alergias.
func TestPatientHistoryRoundTripViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Carlos Pérez"}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history",
		`{"category":"personal","description":"Asma","detail":"Diagnóstico en la infancia"}`, cookie)
	if record.Code != http.StatusCreated {
		t.Fatalf("registrar antecedente: código = %d (%s)", record.Code, record.Body.String())
	}
	entry, _ := decodeMap(t, record)["history_entry"].(map[string]any)
	entryID := int64(entry["id"].(float64))

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/history", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar antecedentes: código = %d (%s)", list.Code, list.Body.String())
	}
	body := decodeMap(t, list)
	if !contieneID(body["history"], entryID) {
		t.Errorf("el antecedente no aparece en el historial completo: %v", body["history"])
	}
	if !contieneID(body["current_history"], entryID) {
		t.Errorf("el antecedente vigente no aparece en current_history: %v", body["current_history"])
	}

	resolve := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history/"+itoa(entryID)+"/resolve",
		`{"reason":"Registrado por error"}`, cookie)
	if resolve.Code != http.StatusOK {
		t.Fatalf("resolver antecedente: código = %d (%s)", resolve.Code, resolve.Body.String())
	}
	if got := decodeMap(t, resolve)["resolved"]; got != true {
		t.Errorf("resolved = %v, se esperaba true", got)
	}

	after := decodeMap(t, h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/history", "", cookie))
	if !contieneID(after["history"], entryID) {
		t.Errorf("el antecedente resuelto desapareció del historial completo: %v", after["history"])
	}
	if contieneID(after["current_history"], entryID) {
		t.Errorf("el antecedente resuelto sigue en current_history: %v", after["current_history"])
	}
}

// TestPatientContentRequiresClinicalPermission es la prueba negativa
// obligatoria: un usuario sin permisos clínicos recibe 403 al leer o escribir
// alergias y antecedentes aunque conozca la URL.
func TestPatientContentRequiresClinicalPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Recepción", "", []string{"patients.read"})
	h.createUser(t, admin, "recepcion", "Clave-Segura-1", roleID)
	reception := h.login(t, "recepcion", "Clave-Segura-1")

	create := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana Ríos"}`, admin)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", create.Code, create.Body.String())
	}
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	if rec := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/allergies", "", reception); rec.Code != http.StatusForbidden {
		t.Errorf("GET alergias sin clinical.records.read: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies", `{"substance":"Penicilina"}`, reception); rec.Code != http.StatusForbidden {
		t.Errorf("POST alergia sin clinical.records.write: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/history", "", reception); rec.Code != http.StatusForbidden {
		t.Errorf("GET antecedentes sin clinical.records.read: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history", `{"category":"personal","description":"Asma"}`, reception); rec.Code != http.StatusForbidden {
		t.Errorf("POST antecedente sin clinical.records.write: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestPatientContentErrorMapping triangula los códigos de error del contenido
// clínico: datos inválidos, recurso inexistente y doble resolución.
func TestPatientContentErrorMapping(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Ana Ríos"}`, cookie)
	patient, _ := decodeMap(t, create)["patient"].(map[string]any)
	patientID := int64(patient["id"].(float64))

	// Datos inválidos: la sustancia es obligatoria.
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies", `{"substance":"   "}`, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("alergia sin sustancia: código = %d, se esperaba %d", rec.Code, http.StatusUnprocessableEntity)
	}
	// Datos inválidos: la categoría del antecedente no existe.
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history", `{"category":"inventada","description":"X"}`, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("antecedente con categoría inválida: código = %d, se esperaba %d", rec.Code, http.StatusUnprocessableEntity)
	}
	// Recurso inexistente.
	if rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies/9999/resolve", `{"reason":"x"}`, cookie); rec.Code != http.StatusNotFound {
		t.Errorf("resolver alergia inexistente: código = %d, se esperaba %d", rec.Code, http.StatusNotFound)
	}
	// Paciente inexistente.
	if rec := h.request(t, http.MethodPost, "/api/patients/9999/allergies", `{"substance":"Penicilina"}`, cookie); rec.Code != http.StatusNotFound {
		t.Errorf("alergia de paciente inexistente: código = %d, se esperaba %d", rec.Code, http.StatusNotFound)
	}

	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/allergies", `{"substance":"Penicilina"}`, cookie)
	allergy, _ := decodeMap(t, record)["allergy"].(map[string]any)
	allergyID := int64(allergy["id"].(float64))
	resolvePath := "/api/patients/" + itoa(patientID) + "/allergies/" + itoa(allergyID) + "/resolve"
	if rec := h.request(t, http.MethodPost, resolvePath, `{"reason":"primera"}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("resolver alergia: código = %d (%s)", rec.Code, rec.Body.String())
	}
	// La segunda resolución choca con la primera.
	if rec := h.request(t, http.MethodPost, resolvePath, `{"reason":"segunda"}`, cookie); rec.Code != http.StatusConflict {
		t.Errorf("doble resolución: código = %d, se esperaba %d", rec.Code, http.StatusConflict)
	}
}
