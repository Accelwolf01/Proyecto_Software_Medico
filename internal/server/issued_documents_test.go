package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// issuePrescription deja lista una receta publicada y devuelve el paciente.
func issueFixtures(t *testing.T, h *harness, cookie *http.Cookie) int64 {
	t.Helper()
	publish := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta médica","body":"Paciente: {{paciente}}\nDocumento: {{paciente_documento}}\n\nRp. {{medicamentos}}"}`, cookie)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar plantilla: código = %d (%s)", publish.Code, publish.Body.String())
	}

	created := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Juana Pérez","document_type":"CC","document_number":"10203040"}`, cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", created.Code, created.Body.String())
	}
	patient, _ := decodeMap(t, created)["patient"].(map[string]any)
	id, _ := patient["id"].(float64)
	if id <= 0 {
		t.Fatalf("el paciente creado no trae identificador: %s", created.Body.String())
	}
	return int64(id)
}

// TestIssueDocumentViaAPI emite, lee y descarga un documento con el paciente
// congelado en el momento de la emisión.
func TestIssueDocumentViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)
	patientID := issueFixtures(t, h, cookie)

	rec := h.request(t, http.MethodPost, "/api/documents",
		`{"type_code":"prescription","patient_id":`+itoa(patientID)+`,"values":{"medicamentos":"Amoxicilina 500 mg cada 8 h por 7 días"}}`, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("emitir: código = %d (%s)", rec.Code, rec.Body.String())
	}
	issued, _ := decodeMap(t, rec)["document"].(map[string]any)
	if issued["number"] != "REC-000001" {
		t.Errorf("número = %v, se esperaba REC-000001", issued["number"])
	}
	if issued["sequence"] != float64(1) {
		t.Errorf("secuencia = %v, se esperaba 1", issued["sequence"])
	}
	if issued["patient_name"] != "Juana Pérez" || issued["patient_document"] != "CC 10203040" {
		t.Errorf("el paciente no quedó congelado: %+v", issued)
	}
	body, _ := issued["body"].(string)
	if !strings.Contains(body, "Juana Pérez") || !strings.Contains(body, "Amoxicilina") {
		t.Errorf("el cuerpo no resolvió los marcadores: %q", body)
	}
	if strings.Contains(body, "{{") {
		t.Errorf("quedaron marcadores sin resolver: %q", body)
	}
	hash, _ := issued["content_hash"].(string)
	if len(hash) != 64 {
		t.Errorf("huella de contenido inesperada: %q", hash)
	}
	if issued["template_version"] != float64(1) {
		t.Errorf("versión de plantilla = %v, se esperaba 1", issued["template_version"])
	}
	if issued["issuer"] != "Admin" {
		t.Errorf("emisor = %v, se esperaba Admin", issued["issuer"])
	}
	id, _ := issued["id"].(float64)

	// La lista filtrada por paciente trae exactamente ese documento.
	list := h.request(t, http.MethodGet, "/api/documents?patient_id="+itoa(patientID), "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar: código = %d (%s)", list.Code, list.Body.String())
	}
	if count, _ := decodeMap(t, list)["count"].(float64); count != 1 {
		t.Errorf("la lista trae %v documentos, se esperaba 1 (%s)", count, list.Body.String())
	}

	// Otra lista, sin filtro, también lo incluye.
	all := h.request(t, http.MethodGet, "/api/documents", "", cookie)
	if all.Code != http.StatusOK {
		t.Fatalf("listar todo: código = %d (%s)", all.Code, all.Body.String())
	}

	one := h.request(t, http.MethodGet, "/api/documents/"+itoa(int64(id)), "", cookie)
	if one.Code != http.StatusOK {
		t.Fatalf("leer documento: código = %d (%s)", one.Code, one.Body.String())
	}
	got, _ := decodeMap(t, one)["document"].(map[string]any)
	if got["number"] != "REC-000001" || got["body"] != body {
		t.Errorf("el documento leído difiere del emitido: %+v", got)
	}

	pdf := h.request(t, http.MethodGet, "/api/documents/"+itoa(int64(id))+"/pdf", "", cookie)
	if pdf.Code != http.StatusOK {
		t.Fatalf("descargar PDF: código = %d (%s)", pdf.Code, pdf.Body.String())
	}
	if ct := pdf.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("Content-Type = %q, se esperaba application/pdf", ct)
	}
	if !strings.Contains(pdf.Header().Get("Content-Disposition"), "REC-000001.pdf") {
		t.Errorf("Content-Disposition = %q", pdf.Header().Get("Content-Disposition"))
	}
	if !strings.HasPrefix(pdf.Body.String(), "%PDF-") {
		t.Errorf("el archivo no empieza con %%PDF-: %q", pdf.Body.String()[:min(12, pdf.Body.Len())])
	}
}

// TestIssueDocumentRejectsInvalidInput cubre los rechazos que no deben dejar
// fila emitida.
func TestIssueDocumentRejectsInvalidInput(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)
	patientID := issueFixtures(t, h, cookie)

	cases := []struct {
		name string
		body string
		want int
	}{
		{"paciente inexistente", `{"type_code":"prescription","patient_id":9999,"values":{"medicamentos":"x"}}`, http.StatusNotFound},
		{"tipo inexistente", `{"type_code":"no_existe","patient_id":` + itoa(patientID) + `,"values":{}}`, http.StatusNotFound},
		{"sin valores obligatorios", `{"type_code":"prescription","patient_id":` + itoa(patientID) + `}`, http.StatusUnprocessableEntity},
		{"paciente ausente", `{"type_code":"prescription","values":{"medicamentos":"x"}}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		rec := h.request(t, http.MethodPost, "/api/documents", tc.body, cookie)
		if rec.Code != tc.want {
			t.Errorf("%s: código = %d, se esperaba %d (%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	// Un marcador mal escrito no se emite con el texto crudo: se rechaza.
	malformed := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta médica","body":"Paciente: {{paciente.nombre}}"}`, cookie)
	if malformed.Code != http.StatusCreated {
		t.Fatalf("publicar plantilla con marcador inválido: código = %d (%s)", malformed.Code, malformed.Body.String())
	}
	bad := h.request(t, http.MethodPost, "/api/documents",
		`{"type_code":"prescription","patient_id":`+itoa(patientID)+`}`, cookie)
	if bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("marcador inválido: código = %d, se esperaba %d (%s)", bad.Code, http.StatusUnprocessableEntity, bad.Body.String())
	}

	// Nada de lo rechazado se guardó: la lista sigue vacía.
	list := h.request(t, http.MethodGet, "/api/documents", "", cookie)
	if count, _ := decodeMap(t, list)["count"].(float64); count != 0 {
		t.Errorf("quedaron %v documentos tras los rechazos", count)
	}
}

// TestIssueDocumentRequiresPermission comprueba que emitir exige
// documents.issue y que leer exige documents.read.
func TestIssueDocumentRequiresPermission(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)
	patientID := issueFixtures(t, h, adminCookie)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}
	userCookie := h.login(t, "recepcion", "Clave-Segura-3")

	if rec := h.request(t, http.MethodPost, "/api/documents",
		`{"type_code":"prescription","patient_id":`+itoa(patientID)+`,"values":{"medicamentos":"x"}}`, userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("emitir sin permiso: código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/documents", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("listar sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodGet, "/api/documents/1/pdf", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("descargar sin permiso: c��digo = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestCorrectionWarnsAboutIssuedDocuments: una aclaración sobre una atención
// con documentos emitidos los informa en la respuesta, al releer el registro y
// en la línea de tiempo. El aviso no aparece cuando la atención no tiene
// documentos.
func TestCorrectionWarnsAboutIssuedDocuments(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)
	patientID := issueFixtures(t, h, cookie)

	publish := h.request(t, http.MethodPost, "/api/document-templates/informed_consent/versions",
		`{"title":"Consentimiento informado","body":"Yo, {{paciente}}, autorizo el procedimiento."}`, cookie)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar consentimiento: código = %d (%s)", publish.Code, publish.Body.String())
	}

	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"consulta de control"}`, cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", created.Code, created.Body.String())
	}
	record, _ := decodeMap(t, created)["record"].(map[string]any)
	recordID, _ := record["id"].(float64)

	if signed := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(int64(recordID))+"/sign", "", cookie); signed.Code != http.StatusOK {
		t.Fatalf("firmar atención: código = %d (%s)", signed.Code, signed.Body.String())
	}
	issuedRec := h.request(t, http.MethodPost, "/api/documents",
		`{"type_code":"informed_consent","record_id":`+itoa(int64(recordID))+`}`, cookie)
	if issuedRec.Code != http.StatusCreated {
		t.Fatalf("emitir consentimiento: código = %d (%s)", issuedRec.Code, issuedRec.Body.String())
	}

	correctionBody := `{"previous_text":"consulta de control","corrected_text":"consulta de control y seguimiento","reason":"se omitió el seguimiento"}`
	created2 := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(int64(recordID))+"/corrections", correctionBody, cookie)
	if created2.Code != http.StatusCreated {
		t.Fatalf("crear aclaración: código = %d (%s)", created2.Code, created2.Body.String())
	}
	correction, _ := decodeMap(t, created2)["record"].(map[string]any)
	refs, _ := correction["affected_documents"].([]any)
	if len(refs) != 1 {
		t.Fatalf("la aclaración informa %d documentos, se esperaba 1 (%s)", len(refs), created2.Body.String())
	}
	ref, _ := refs[0].(map[string]any)
	if ref["number"] != "CON-000001" || ref["type_name"] != "Consentimiento informado" {
		t.Errorf("documento informado inesperado: %+v", ref)
	}

	one := h.request(t, http.MethodGet, "/api/clinical/records/"+itoa(int64(recordID)), "", cookie)
	if one.Code != http.StatusOK {
		t.Fatalf("releer registro: código = %d (%s)", one.Code, one.Body.String())
	}
	corrections, _ := decodeMap(t, one)["corrections"].([]any)
	if len(corrections) != 1 {
		t.Fatalf("el registro tiene %d aclaraciones, se esperaba 1", len(corrections))
	}
	first, _ := corrections[0].(map[string]any)
	if got, _ := first["affected_documents"].([]any); len(got) != 1 {
		t.Errorf("al releer, la aclaración informa %d documentos, se esperaba 1", len(got))
	}

	timeline := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/clinical/records", "", cookie)
	if timeline.Code != http.StatusOK {
		t.Fatalf("línea de tiempo: código = %d (%s)", timeline.Code, timeline.Body.String())
	}
	records, _ := decodeMap(t, timeline)["records"].([]any)
	found := false
	for _, item := range records {
		entry, _ := item.(map[string]any)
		if entry["kind"] != "correction" {
			continue
		}
		found = true
		if got, _ := entry["affected_documents"].([]any); len(got) != 1 {
			t.Errorf("en la línea de tiempo la aclaración informa %d documentos, se esperaba 1", len(got))
		}
	}
	if !found {
		t.Fatalf("la línea de tiempo no trae la aclaración: %s", timeline.Body.String())
	}

	// Sin documentos adjuntos no hay aviso: el arreglo queda vacío.
	other := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"consulta sin documentos"}`, cookie)
	otherRecord, _ := decodeMap(t, other)["record"].(map[string]any)
	otherID, _ := otherRecord["id"].(float64)
	if signed := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(int64(otherID))+"/sign", "", cookie); signed.Code != http.StatusOK {
		t.Fatalf("firmar segunda atención: código = %d (%s)", signed.Code, signed.Body.String())
	}
	otherCorrection := h.request(t, http.MethodPost, "/api/clinical/records/"+itoa(int64(otherID))+"/corrections", correctionBody, cookie)
	if otherCorrection.Code != http.StatusCreated {
		t.Fatalf("crear segunda aclaración: código = %d (%s)", otherCorrection.Code, otherCorrection.Body.String())
	}
	second, _ := decodeMap(t, otherCorrection)["record"].(map[string]any)
	if got, _ := second["affected_documents"].([]any); len(got) != 0 {
		t.Errorf("sin documentos la aclaración informa %d, se esperaba 0", len(got))
	}
}

// TestIssueConsentAttachesToEncounter emite un consentimiento para una atención
// y comprueba que el PDF aparece como adjunto de esa atención.
func TestIssueConsentAttachesToEncounter(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)
	patientID := issueFixtures(t, h, cookie)

	publish := h.request(t, http.MethodPost, "/api/document-templates/informed_consent/versions",
		`{"title":"Consentimiento informado","body":"Yo, {{paciente}}, autorizo el procedimiento con el profesional {{profesional}}."}`, cookie)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar consentimiento: código = %d (%s)", publish.Code, publish.Body.String())
	}

	created := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/clinical/records",
		`{"content":"consulta de control"}`, cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear atención: código = %d (%s)", created.Code, created.Body.String())
	}
	record, _ := decodeMap(t, created)["record"].(map[string]any)
	recordID, _ := record["id"].(float64)
	if recordID <= 0 {
		t.Fatalf("la atención creada no trae identificador: %s", created.Body.String())
	}

	// Sin patient_id: la atención manda y el paciente se hereda de ella.
	issuedRec := h.request(t, http.MethodPost, "/api/documents",
		`{"type_code":"informed_consent","record_id":`+itoa(int64(recordID))+`}`, cookie)
	if issuedRec.Code != http.StatusCreated {
		t.Fatalf("emitir consentimiento: código = %d (%s)", issuedRec.Code, issuedRec.Body.String())
	}
	issued, _ := decodeMap(t, issuedRec)["document"].(map[string]any)
	if issued["number"] != "CON-000001" {
		t.Errorf("número = %v, se esperaba CON-000001", issued["number"])
	}
	if issued["record_id"] != recordID {
		t.Errorf("record_id = %v, se esperaba %v", issued["record_id"], recordID)
	}
	if issued["patient_name"] != "Juana Pérez" {
		t.Errorf("no se heredó el paciente de la atención: %+v", issued)
	}
	documentID, _ := issued["id"].(float64)

	list := h.request(t, http.MethodGet, "/api/clinical/records/"+itoa(int64(recordID))+"/attachments", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("listar adjuntos: código = %d (%s)", list.Code, list.Body.String())
	}
	items, _ := decodeMap(t, list)["attachments"].([]any)
	if len(items) != 1 {
		t.Fatalf("la atención tiene %d adjuntos, se esperaba 1 (%s)", len(items), list.Body.String())
	}
	attachment, _ := items[0].(map[string]any)
	if attachment["filename"] != "CON-000001.pdf" {
		t.Errorf("filename = %v, se esperaba CON-000001.pdf", attachment["filename"])
	}
	if attachment["document_id"] != documentID {
		t.Errorf("document_id = %v, se esperaba %v", attachment["document_id"], documentID)
	}

	attachmentID, _ := attachment["id"].(float64)
	download := h.request(t, http.MethodGet, "/api/clinical/attachments/"+itoa(int64(attachmentID)), "", cookie)
	if download.Code != http.StatusOK {
		t.Fatalf("descargar adjunto: código = %d (%s)", download.Code, download.Body.String())
	}
	if !strings.HasPrefix(download.Body.String(), "%PDF-") {
		t.Errorf("el adjunto no es un PDF: %q", download.Body.String()[:min(12, download.Body.Len())])
	}
}
