package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// privacyNoticeFixtures publica el aviso de privacidad y crea un paciente.
func privacyNoticeFixtures(t *testing.T, h *harness, cookie *http.Cookie, body string) int64 {
	t.Helper()
	publish := h.request(t, http.MethodPost, "/api/document-templates/privacy_notice/versions",
		`{"title":"Aviso de privacidad","body":"`+body+`"}`, cookie)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar el aviso: código = %d (%s)", publish.Code, publish.Body.String())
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

// TestPrivacyNoticeDeliveryViaAPI registra la entrega, congela la versión
// vigente y conserva la anterior cuando se publica una nueva.
func TestPrivacyNoticeDeliveryViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	patientID := privacyNoticeFixtures(t, h, admin, "Texto de la versión uno.")

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries",
		`{"recipient_name":"Juana Pérez","recipient_document":"10203040","recipient_relationship":"titular","medium":"papel"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("registrar la entrega: código = %d (%s)", rec.Code, rec.Body.String())
	}
	delivery, _ := decodeMap(t, rec)["delivery"].(map[string]any)
	if delivery["template_version"] != float64(1) {
		t.Errorf("versión = %v, se esperaba 1", delivery["template_version"])
	}
	if delivery["body"] != "Texto de la versión uno." {
		t.Errorf("cuerpo congelado = %q", delivery["body"])
	}
	if hash, _ := delivery["body_hash"].(string); len(hash) != 64 {
		t.Errorf("huella del cuerpo inesperada: %q", hash)
	}
	if delivery["recipient_name"] != "Juana Pérez" || delivery["medium"] != "papel" {
		t.Errorf("la constancia no guardó a quién ni cómo: %+v", delivery)
	}
	if at, _ := delivery["delivered_at"].(string); at == "" {
		t.Error("la constancia no trae el momento de la entrega")
	}

	// Publicar una versión nueva no altera la constancia anterior y la siguiente
	// entrega usa la nueva.
	publish := h.request(t, http.MethodPost, "/api/document-templates/privacy_notice/versions",
		`{"title":"Aviso de privacidad","body":"Texto de la versión dos."}`, admin)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar la v2: código = %d (%s)", publish.Code, publish.Body.String())
	}
	rec = h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries",
		`{"recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"en_pantalla"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("registrar la segunda entrega: código = %d (%s)", rec.Code, rec.Body.String())
	}
	second, _ := decodeMap(t, rec)["delivery"].(map[string]any)
	if second["template_version"] != float64(2) || second["body"] != "Texto de la versión dos." {
		t.Errorf("la segunda entrega debe usar la v2: %+v", second)
	}

	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries", "", admin)
	if list.Code != http.StatusOK {
		t.Fatalf("listar: código = %d (%s)", list.Code, list.Body.String())
	}
	body := decodeMap(t, list)
	if count, _ := body["count"].(float64); count != 2 {
		t.Fatalf("la lista trae %v entregas, se esperaban 2 (%s)", count, list.Body.String())
	}
	items, _ := body["deliveries"].([]any)
	first, _ := items[0].(map[string]any)
	if first["body"] != "Texto de la versión uno." {
		t.Errorf("la primera constancia debe conservar la v1: %+v", first)
	}
}

// TestPrivacyNoticeDeliveryRequiresPublishedTemplate: sin aviso publicado no hay
// qué entregar y la API lo dice con un conflicto, no con un error interno.
func TestPrivacyNoticeDeliveryRequiresPublishedTemplate(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	created := h.request(t, http.MethodPost, "/api/patients",
		`{"full_name":"Juana Pérez","document_type":"CC","document_number":"10203040"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("crear paciente: código = %d (%s)", created.Code, created.Body.String())
	}
	patient, _ := decodeMap(t, created)["patient"].(map[string]any)
	id, _ := patient["id"].(float64)

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(int64(id))+"/privacy-notice-deliveries",
		`{"recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"papel"}`, admin)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "aviso de privacidad") {
		t.Errorf("el error no menciona el aviso: %s", rec.Body.String())
	}
}

// TestSecretaryCanDeliverPrivacyNotice: la constancia la registra quien recibe al
// paciente, sin necesidad de emitir documentos.
func TestSecretaryCanDeliverPrivacyNotice(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	patientID := privacyNoticeFixtures(t, h, admin, "Texto del aviso.")

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	h.createUser(t, admin, "recepcion", "Clave-Segura-3", roleID)
	secretary := h.login(t, "recepcion", "Clave-Segura-3")

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries",
		`{"recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"papel"}`, secretary)
	if rec.Code != http.StatusCreated {
		t.Fatalf("la secretaría no pudo registrar la entrega: código = %d (%s)", rec.Code, rec.Body.String())
	}
	list := h.request(t, http.MethodGet, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries", "", secretary)
	if list.Code != http.StatusOK {
		t.Fatalf("la secretaría no pudo leer la constancia: código = %d (%s)", list.Code, list.Body.String())
	}
}

// TestPrivacyNoticeDeliveryRequiresItsPermission: leer no autoriza a entregar.
func TestPrivacyNoticeDeliveryRequiresItsPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	patientID := privacyNoticeFixtures(t, h, admin, "Texto del aviso.")

	roleID := h.createRole(t, admin, "Solo lectura", "", []string{"documents.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-4", roleID)
	reader := h.login(t, "lector", "Clave-Segura-4")

	rec := h.request(t, http.MethodPost, "/api/patients/"+itoa(patientID)+"/privacy-notice-deliveries",
		`{"recipient_name":"Juana Pérez","recipient_relationship":"titular","medium":"papel"}`, reader)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}
