package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestEncounterTemplateSeedViaAPI comprueba que la plantilla sembrada de una
// especialidad llega por HTTP con las secciones generales en orden.
func TestEncounterTemplateSeedViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	get := h.request(t, http.MethodGet, "/api/catalog/specialties/medicine/encounter-template", "", cookie)
	if get.Code != http.StatusOK {
		t.Fatalf("leer plantilla: código = %d (%s)", get.Code, get.Body.String())
	}
	body := decodeMap(t, get)
	tmpl, _ := body["template"].(map[string]any)
	if tmpl == nil || tmpl["specialty_code"] != "medicine" {
		t.Errorf("la plantilla no corresponde a medicine: %+v", tmpl)
	}
	fields, _ := body["fields"].([]any)
	want := []string{
		"motivo_consulta", "enfermedad_actual", "antecedentes", "presion_arterial",
		"temperatura", "peso_kg", "talla_cm", "examen_fisico", "diagnostico",
		"plan", "recomendaciones",
	}
	if len(fields) != len(want) {
		t.Fatalf("se esperaban %d secciones, se obtuvieron %d (%s)", len(want), len(fields), get.Body.String())
	}
	for i, key := range want {
		field, _ := fields[i].(map[string]any)
		if field["key"] != key {
			t.Errorf("sección %d: key = %v, se esperaba %q", i, field["key"], key)
		}
	}
}

// TestSetEncounterTemplateViaAPI cubre el reemplazo completo de las secciones:
// fijar tres secciones propias, recuperarlas en orden y comprobar que las
// secciones base anteriores ya no están.
func TestSetEncounterTemplateViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	put := h.request(t, http.MethodPut, "/api/catalog/specialties/medicine/encounter-template",
		`{"fields":[
			{"key":"motivo","label":"Motivo","field_type":"textarea","position":0,"required":true},
			{"key":"examen","label":"Examen físico","field_type":"textarea","position":1},
			{"key":"indicaciones","label":"Indicaciones","field_type":"select","options":["reposo","control"],"position":2}
		]}`, cookie)
	if put.Code != http.StatusOK {
		t.Fatalf("fijar plantilla: código = %d (%s)", put.Code, put.Body.String())
	}

	get := h.request(t, http.MethodGet, "/api/catalog/specialties/medicine/encounter-template", "", cookie)
	if get.Code != http.StatusOK {
		t.Fatalf("leer plantilla: código = %d (%s)", get.Code, get.Body.String())
	}
	body := decodeMap(t, get)
	fields, _ := body["fields"].([]any)
	want := []string{"motivo", "examen", "indicaciones"}
	if len(fields) != len(want) {
		t.Fatalf("se esperaban %d secciones, se obtuvieron %d (%s)", len(want), len(fields), get.Body.String())
	}
	for i, key := range want {
		field, _ := fields[i].(map[string]any)
		if field["key"] != key {
			t.Errorf("sección %d: key = %v, se esperaba %q", i, field["key"], key)
		}
	}

	// Las secciones base sembradas fueron reemplazadas por completo.
	if strings.Contains(get.Body.String(), "motivo_consulta") || strings.Contains(get.Body.String(), "hallazgos") {
		t.Errorf("las secciones base anteriores siguen presentes: %s", get.Body.String())
	}
}

// TestEncounterTemplateRequiresCatalogPermission es la prueba negativa: un
// usuario sin catalog.read no lee y sin catalog.manage no escribe.
func TestEncounterTemplateRequiresCatalogPermission(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}
	userCookie := h.login(t, "recepcion", "Clave-Segura-3")

	if rec := h.request(t, http.MethodGet, "/api/catalog/specialties/medicine/encounter-template", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("leer plantilla sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPut, "/api/catalog/specialties/medicine/encounter-template",
		`{"fields":[{"key":"motivo","label":"Motivo","field_type":"text","position":0}]}`, userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("fijar plantilla sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestProfessionalReadsEncounterTemplate comprueba que el médico puede leer las
// especialidades y la plantilla de la atención: sin esa lectura, el formulario
// para registrar la consulta le llega vacío al profesional. Parametrizar sigue
// siendo del administrador.
func TestProfessionalReadsEncounterTemplate(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	role := h.request(t, http.MethodPost, "/api/roles",
		`{"name":"Profesional de prueba","preset_key":"professional"}`, adminCookie)
	if role.Code != http.StatusCreated {
		t.Fatalf("crear rol: código = %d (%s)", role.Code, role.Body.String())
	}
	roleBody, _ := decodeMap(t, role)["role"].(map[string]any)
	roleID := int64(roleBody["id"].(float64))

	user := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Doctora Prueba","username":"doctora","password":"Clave-Segura-3","role_id":`+itoa(roleID)+`}`, adminCookie)
	if user.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", user.Code, user.Body.String())
	}
	medica := h.login(t, "doctora", "Clave-Segura-3")

	if rec := h.request(t, http.MethodGet, "/api/catalog/specialties", "", medica); rec.Code != http.StatusOK {
		t.Errorf("listar especialidades con permiso clínico: código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}

	get := h.request(t, http.MethodGet, "/api/catalog/specialties/medicine/encounter-template", "", medica)
	if get.Code != http.StatusOK {
		t.Fatalf("leer plantilla con permiso clínico: código = %d (%s)", get.Code, get.Body.String())
	}
	body := decodeMap(t, get)
	fields, _ := body["fields"].([]any)
	if len(fields) == 0 {
		t.Errorf("la plantilla de la especialidad llegó sin secciones: %s", get.Body.String())
	}

	if rec := h.request(t, http.MethodPut, "/api/catalog/specialties/medicine/encounter-template",
		`{"fields":[{"key":"motivo","label":"Motivo","field_type":"text","position":0}]}`, medica); rec.Code != http.StatusForbidden {
		t.Errorf("editar plantilla sin catalog.manage: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestSetEncounterTemplateRejectsInvalid comprueba que un tipo de sección
// desconocido o una etiqueta vacía se rechazan con 422.
func TestSetEncounterTemplateRejectsInvalid(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	badType := h.request(t, http.MethodPut, "/api/catalog/specialties/medicine/encounter-template",
		`{"fields":[{"key":"motivo","label":"Motivo","field_type":"video","position":0}]}`, cookie)
	if badType.Code != http.StatusUnprocessableEntity {
		t.Errorf("tipo de sección inválido: código = %d, se esperaba %d (%s)", badType.Code, http.StatusUnprocessableEntity, badType.Body.String())
	}

	emptyLabel := h.request(t, http.MethodPut, "/api/catalog/specialties/medicine/encounter-template",
		`{"fields":[{"key":"motivo","label":"","field_type":"text","position":0}]}`, cookie)
	if emptyLabel.Code != http.StatusUnprocessableEntity {
		t.Errorf("etiqueta vacía: código = %d, se esperaba %d (%s)", emptyLabel.Code, http.StatusUnprocessableEntity, emptyLabel.Body.String())
	}
}
