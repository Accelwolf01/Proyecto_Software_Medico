package server_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

// signedEncounter crea una atención y la firma, que es el requisito para que
// entre en la copia de la historia.
func signedEncounter(t *testing.T, h *harness, cookie *http.Cookie, patientID int64, content string) int64 {
	t.Helper()
	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"`+content+`"}`, cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear la atención: código = %d (%s)", created.Code, created.Body.String())
	}
	recordID := idFrom(t, created, "record")
	signed := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/sign", "", cookie)
	if signed.Code != http.StatusOK {
		t.Fatalf("firmar la atención: código = %d (%s)", signed.Code, signed.Body.String())
	}
	return recordID
}

// TestHistoryDeliveryViaAPI entrega la copia, guarda la constancia y permite
// descargar exactamente el archivo registrado.
func TestHistoryDeliveryViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	created := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Juana Pérez","document_type":"CC","document_number":"10203040"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", created.Code, created.Body.String())
	}
	patientID := idFrom(t, created, "patient")
	signedEncounter(t, h, admin, patientID, "Consulta por dolor lumbar.")

	req := `{"scope":"total","recipient_name":"Juana Pérez","recipient_document":"10203040",` +
		`"recipient_relationship":"titular","medium":"electronico","notes":"Entrega presencial"}`
	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history-deliveries", req, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("entregar la copia: código = %d (%s)", rec.Code, rec.Body.String())
	}
	delivery, _ := decodeMap(t, rec)["delivery"].(map[string]any)
	if delivery["scope"] != "total" || delivery["medium"] != "electronico" {
		t.Errorf("alcance o medio inesperados: %+v", delivery)
	}
	if delivery["record_count"] != float64(1) {
		t.Errorf("registros = %v, se esperaba 1", delivery["record_count"])
	}
	if size, _ := delivery["content_size"].(float64); size <= 0 {
		t.Errorf("tamaño inválido: %v", delivery["content_size"])
	}
	for _, key := range []string{"records_hash", "content_sha256"} {
		if hash, _ := delivery[key].(string); len(hash) != 64 {
			t.Errorf("%s inesperado: %q", key, hash)
		}
	}
	if delivery["patient_name"] != "Juana Pérez" || delivery["patient_document"] != "CC 10203040" {
		t.Errorf("identidad congelada inesperada: %+v", delivery)
	}
	deliveryID, _ := delivery["id"].(float64)

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/history-deliveries", "", admin)
	if list.Code != http.StatusOK {
		t.Fatalf("listar las copias: código = %d (%s)", list.Code, list.Body.String())
	}
	if count, _ := decodeMap(t, list)["count"].(float64); count != 1 {
		t.Fatalf("la lista trae %v constancias, se esperaba 1 (%s)", count, list.Body.String())
	}

	file := h.request(t, http.MethodGet, "/api/history-deliveries/"+itoa(int64(deliveryID))+"/file", "", admin)
	if file.Code != http.StatusOK {
		t.Fatalf("descargar la copia: código = %d (%s)", file.Code, file.Body.String())
	}
	if contentType := file.Header().Get("Content-Type"); contentType != "application/zip" {
		t.Errorf("Content-Type = %q", contentType)
	}
	if disposition := file.Header().Get("Content-Disposition"); !strings.Contains(disposition, "historia-clinica-") {
		t.Errorf("Content-Disposition = %q", disposition)
	}
	if !bytes.HasPrefix(file.Body.Bytes(), []byte("PK")) {
		t.Errorf("la descarga no es un ZIP: %q", file.Body.Bytes()[:minInt(8, file.Body.Len())])
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestHistoryDeliveryRequiresSignedRecords: sin registros firmados no hay copia
// que entregar y se responde con un conflicto.
func TestHistoryDeliveryRequiresSignedRecords(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	created := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Juana Pérez"}`, admin)
	patientID := idFrom(t, created, "patient")

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history-deliveries",
		`{"scope":"total","recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"electronico"}`, admin)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "firmadas") {
		t.Errorf("el error no explica que faltan registros firmados: %s", rec.Body.String())
	}
}

// TestHistoryDeliveryRequiresExportPermission: leer la historia no autoriza a
// sacarla del consultorio.
func TestHistoryDeliveryRequiresExportPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	created := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Juana Pérez"}`, admin)
	patientID := idFrom(t, created, "patient")
	signedEncounter(t, h, admin, patientID, "Atención.")

	roleID := h.createRole(t, admin, "Solo lectura clínica", "", []string{"clinical.records.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-5", roleID)
	reader := h.login(t, "lector", "Clave-Segura-5")

	if list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/history-deliveries", "", reader); list.Code != http.StatusOK {
		t.Fatalf("leer las constancias: código = %d (%s)", list.Code, list.Body.String())
	}
	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history-deliveries",
		`{"scope":"total","recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"electronico"}`, reader)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

// TestHistoryDeliveryValidatesInput: el alcance y el período se validan antes de
// tocar la historia.
func TestHistoryDeliveryValidatesInput(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	created := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Juana Pérez"}`, admin)
	patientID := idFrom(t, created, "patient")
	signedEncounter(t, h, admin, patientID, "Atención.")

	cases := map[string]string{
		"alcance desconocido": `{"scope":"todo","recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"electronico"}`,
		"fechas invertidas":   `{"scope":"parcial","from_date":"2026-10-20","to_date":"2026-10-01","recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"electronico"}`,
		"sin receptor":        `{"scope":"total","recipient_name":"","recipient_relationship":"titular","medium":"electronico"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/history-deliveries", body, admin)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
			}
		})
	}
}
