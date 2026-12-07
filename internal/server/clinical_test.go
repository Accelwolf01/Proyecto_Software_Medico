package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// idFrom devuelve el id del objeto anidado bajo key en la respuesta.
func idFrom(t *testing.T, rec *httptest.ResponseRecorder, key string) int64 {
	t.Helper()
	object, _ := decodeMap(t, rec)[key].(map[string]any)
	id, _ := object["id"].(float64)
	if id == 0 {
		t.Fatalf("la respuesta no trae %s.id: %s", key, rec.Body.String())
	}
	return int64(id)
}

// TestClinicalTimelineExposesOriginalAndCorrection recorre el camino completo
// por HTTP: alta de atención, firma, aclaración y lectura de la línea de tiempo.
// El original y su aclaración se muestran juntos y el original no cambia.
func TestClinicalTimelineExposesOriginalAndCorrection(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente Uno"}`, admin)
	if patient.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", patient.Code, patient.Body.String())
	}
	patientID := idFrom(t, patient, "patient")

	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"50 mg cada 12 h"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", created.Code, created.Body.String())
	}
	recordID := idFrom(t, created, "record")
	if signed, _ := decodeMap(t, created)["record"].(map[string]any)["signed"].(bool); signed {
		t.Error("la atención nació firmada")
	}

	signed := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/sign", "", admin)
	if signed.Code != http.StatusOK {
		t.Fatalf("firmar: código = %d (%s)", signed.Code, signed.Body.String())
	}
	signedRecord := decodeMap(t, signed)["record"].(map[string]any)
	if signedRecord["signed"] != true || signedRecord["signed_at"] == "" {
		t.Errorf("la firma no selló el registro: %v", signedRecord)
	}

	correction := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/corrections",
		`{"previous_text":"50 mg cada 12 h","corrected_text":"25 mg cada 12 h","reason":"error de transcripción"}`, admin)
	if correction.Code != http.StatusCreated {
		t.Fatalf("aclarar: código = %d (%s)", correction.Code, correction.Body.String())
	}
	correctionJSON := decodeMap(t, correction)["record"].(map[string]any)
	if correctionJSON["kind"] != "correction" || correctionJSON["corrects_record_id"] != float64(recordID) {
		t.Errorf("aclaración mal referenciada: %v", correctionJSON)
	}

	timeline := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/clinical/records", "", admin)
	if timeline.Code != http.StatusOK {
		t.Fatalf("línea de tiempo: código = %d (%s)", timeline.Code, timeline.Body.String())
	}
	body := decodeMap(t, timeline)
	if count, _ := body["count"].(float64); count != 2 {
		t.Fatalf("count = %v, se esperaban 2 registros", body["count"])
	}
	records, _ := body["records"].([]any)
	original := records[0].(map[string]any)
	if original["content"] != "50 mg cada 12 h" {
		t.Errorf("el original cambió: %v", original["content"])
	}
	if original["signed"] != true {
		t.Error("el original no figura firmado en la línea de tiempo")
	}

	single := h.request(t, http.MethodGet, "/api/clinical/records/"+itoa(recordID), "", admin)
	if single.Code != http.StatusOK {
		t.Fatalf("leer registro: código = %d (%s)", single.Code, single.Body.String())
	}
	singleBody := decodeMap(t, single)
	corrections, _ := singleBody["corrections"].([]any)
	if len(corrections) != 1 {
		t.Errorf("se esperaba 1 aclaración junto al original, se obtuvieron %d", len(corrections))
	}
}

// TestDraftEditIsRejectedAfterSigning: el camino HTTP también respeta el cierre.
// Editar un borrador responde 200; editar el mismo registro firmado, 409.
func TestDraftEditIsRejectedAfterSigning(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente Dos"}`, admin)
	patientID := idFrom(t, patient, "patient")
	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"borrador"}`, admin)
	recordID := idFrom(t, created, "record")

	edit := h.request(t, http.MethodPut, "/api/clinical/records/"+itoa(recordID), `{"content":"editado"}`, admin)
	if edit.Code != http.StatusOK {
		t.Fatalf("editar borrador: código = %d (%s)", edit.Code, edit.Body.String())
	}

	sign := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/sign", "", admin)
	if sign.Code != http.StatusOK {
		t.Fatalf("firmar: código = %d (%s)", sign.Code, sign.Body.String())
	}

	late := h.request(t, http.MethodPut, "/api/clinical/records/"+itoa(recordID), `{"content":"tarde"}`, admin)
	if late.Code != http.StatusConflict {
		t.Fatalf("editar firmado: código = %d, se esperaba %d", late.Code, http.StatusConflict)
	}
}

// TestClinicalRoutesDenyWithoutPermission refuerza la denegación por defecto: un
// usuario sin capacidades clínicas recibe 403 en todas las rutas nuevas, aunque
// llame la API directamente.
func TestClinicalRoutesDenyWithoutPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	roleID := h.createRole(t, admin, "Solo pacientes", "", []string{"patients.read"})
	h.createUser(t, admin, "sola", "Clave-Segura-1", roleID)
	cookie := h.login(t, "sola", "Clave-Segura-1")

	cases := []struct{ method, path, body string }{
		{http.MethodGet, "/api/patients/1/clinical/records", ""},
		{http.MethodPost, "/api/patients/1/clinical/records", `{"content":"x"}`},
		{http.MethodGet, "/api/clinical/records/1", ""},
		{http.MethodPut, "/api/clinical/records/1", `{"content":"x"}`},
		{http.MethodPost, "/api/clinical/records/1/sign", ""},
		{http.MethodPost, "/api/clinical/records/1/corrections", `{"previous_text":"a","corrected_text":"b","reason":"c"}`},
	}
	for _, tc := range cases {
		rec := h.request(t, tc.method, tc.path, tc.body, cookie)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: código = %d, se esperaba %d", tc.method, tc.path, rec.Code, http.StatusForbidden)
		}
	}
}

// TestSignedCorrectionRejectsHttpEdit: el endpoint de edición tampoco toca una
// aclaración firmada. El ciclo se cierra igual que la atención.
func TestSignedCorrectionRejectsHttpEdit(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente Tres"}`, admin)
	patientID := idFrom(t, patient, "patient")
	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"dosis original"}`, admin)
	recordID := idFrom(t, created, "record")
	if sign := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/sign", "", admin); sign.Code != http.StatusOK {
		t.Fatalf("firmar la atención: código = %d (%s)", sign.Code, sign.Body.String())
	}

	correction := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/corrections",
		`{"previous_text":"dosis original","corrected_text":"dosis correcta","reason":"error"}`, admin)
	if correction.Code != http.StatusCreated {
		t.Fatalf("crear la aclaración: código = %d (%s)", correction.Code, correction.Body.String())
	}
	correctionID := idFrom(t, correction, "record")
	if sign := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(correctionID)+"/sign", "", admin); sign.Code != http.StatusOK {
		t.Fatalf("firmar la aclaración: código = %d (%s)", sign.Code, sign.Body.String())
	}

	late := h.request(t, http.MethodPut, "/api/clinical/records/"+itoa(correctionID), `{"content":"alterado"}`, admin)
	if late.Code != http.StatusConflict {
		t.Fatalf("editar la aclaración firmada: código = %d, se esperaba %d", late.Code, http.StatusConflict)
	}
}
