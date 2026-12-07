package server_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

// uploadAttachment arma una petición multipart con el archivo en el campo
// "file" y, opcionalmente, el valor del formulario "media_type".
func (h *harness) uploadAttachment(t *testing.T, recordID int64, filename, mediaType string, content []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("no se pudo preparar el formulario: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("no se pudo escribir el contenido: %v", err)
	}
	if mediaType != "" {
		if err := writer.WriteField("media_type", mediaType); err != nil {
			t.Fatalf("no se pudo escribir el tipo de contenido: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("no se pudo cerrar el formulario: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/clinical/records/"+itoa(recordID)+"/attachments", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

// createPatientAndRecord deja un paciente y una atención listos para adjuntar.
func (h *harness) createPatientAndRecord(t *testing.T, cookie *http.Cookie) (int64, int64) {
	t.Helper()
	patient := h.request(t, http.MethodPost, "/api/patients", `{"full_name":"Paciente Adjuntos"}`, cookie)
	if patient.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", patient.Code, patient.Body.String())
	}
	patientID := idFrom(t, patient, "patient")
	record := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"atención con adjuntos"}`, cookie)
	if record.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", record.Code, record.Body.String())
	}
	return patientID, idFrom(t, record, "record")
}

// TestAttachmentUploadListDownloadViaAPI recorre el camino completo por HTTP:
// subir un adjunto, listarlo y descargarlo con el mismo contenido.
func TestAttachmentUploadListDownloadViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	_, recordID := h.createPatientAndRecord(t, admin)

	content := []byte("resultado de laboratorio: hemograma dentro de parámetros")

	upload := h.uploadAttachment(t, recordID, "hemograma.txt", "text/plain", content, admin)
	if upload.Code != http.StatusCreated {
		t.Fatalf("subir adjunto: código = %d, se esperaba %d (%s)", upload.Code, http.StatusCreated, upload.Body.String())
	}
	attachment, _ := decodeMap(t, upload)["attachment"].(map[string]any)
	if sha, _ := attachment["sha256"].(string); sha == "" {
		t.Errorf("el adjunto no trae sha256: %v", attachment)
	}
	if size, _ := attachment["size_bytes"].(float64); int64(size) != int64(len(content)) {
		t.Errorf("size_bytes = %v, se esperaba %d", attachment["size_bytes"], len(content))
	}
	if attachment["media_type"] != "text/plain" {
		t.Errorf("media_type = %v, se esperaba text/plain", attachment["media_type"])
	}
	attachmentID := int64(attachment["id"].(float64))

	list := h.request(t, http.MethodGet, "/api/clinical/records/"+itoa(recordID)+"/attachments", "", admin)
	if list.Code != http.StatusOK {
		t.Fatalf("listar adjuntos: código = %d (%s)", list.Code, list.Body.String())
	}
	items, _ := decodeMap(t, list)["attachments"].([]any)
	if len(items) != 1 {
		t.Fatalf("se esperaba 1 adjunto, se obtuvieron %d", len(items))
	}

	download := h.request(t, http.MethodGet, "/api/clinical/attachments/"+itoa(attachmentID), "", admin)
	if download.Code != http.StatusOK {
		t.Fatalf("descargar adjunto: código = %d (%s)", download.Code, download.Body.String())
	}
	if got := download.Header().Get("Content-Type"); got != "text/plain" {
		t.Errorf("Content-Type = %q, se esperaba text/plain", got)
	}
	if !bytes.Equal(download.Body.Bytes(), content) {
		t.Errorf("el contenido descargado no coincide: %q", download.Body.String())
	}
}

// TestAttachmentUploadRequiresClinicalWrite es la prueba negativa: un usuario sin
// clinical.records.write no puede subir adjuntos aunque llame la API directo.
func TestAttachmentUploadRequiresClinicalWrite(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	_, recordID := h.createPatientAndRecord(t, admin)

	roleID := h.createRole(t, admin, "Solo lectura clínica", "", []string{"clinical.records.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-4", roleID)
	cookie := h.login(t, "lector", "Clave-Segura-4")

	rec := h.uploadAttachment(t, recordID, "x.txt", "text/plain", []byte("contenido"), cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("subir sin clinical.records.write: código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

// TestAttachmentTooLargeIsRejected comprueba el tope de 25 MiB: un contenido un
// byte por encima del límite se rechaza con 413. El cuerpo supera el tope del
// servicio pero queda por debajo del tope del cuerpo multipart, de modo que la
// barrera que actúa es la del servicio.
func TestAttachmentTooLargeIsRejected(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	_, recordID := h.createPatientAndRecord(t, admin)

	oversized := make([]byte, (25<<20)+1)
	rec := h.uploadAttachment(t, recordID, "grande.bin", "application/octet-stream", oversized, admin)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("subir adjunto demasiado grande: código = %d, se esperaba %d (%s)", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}

// TestAttachmentOversizedBodyIsRejected cubre la primera barrera: un cuerpo
// multipart por encima del tope de la petición se rechaza con 413 sin llegar a
// completar la carga.
func TestAttachmentOversizedBodyIsRejected(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	_, recordID := h.createPatientAndRecord(t, admin)

	// Un byte por encima del tope del cuerpo de la petición (26 MiB), de modo que
	// la barrera que actúa es la del propio cuerpo, no la del servicio.
	body := make([]byte, (26<<20)+1)
	rec := h.uploadAttachment(t, recordID, "enorme.bin", "application/octet-stream", body, admin)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("subir un cuerpo sobredimensionado: código = %d, se esperaba %d (%s)", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}

// TestAttachmentToUnknownRecordIsNotFound: adjuntar a una atención inexistente
// responde 404.
func TestAttachmentToUnknownRecordIsNotFound(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	rec := h.uploadAttachment(t, 999999, "x.txt", "text/plain", []byte("contenido"), admin)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("subir a atención inexistente: código = %d, se esperaba %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

// TestAttachmentDownloadMissingIsNotFound: descargar un adjunto inexistente
// responde 404.
func TestAttachmentDownloadMissingIsNotFound(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/clinical/attachments/999999", "", admin)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("descargar adjunto inexistente: código = %d, se esperaba %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}
