package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestDocumentTypesSeedViaAPI comprueba que el catálogo sembrado llega por HTTP
// con su prefijo de numeración.
func TestDocumentTypesSeedViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/document-types", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("listar tipos: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	types, _ := body["types"].([]any)
	// 3 tipos originales + 2 nuevos de la migración 0030 (incapacity, recommendations)
	if len(types) != 5 {
		t.Fatalf("se esperaban 5 tipos, hay %d (%s)", len(types), rec.Body.String())
	}
	first, _ := types[0].(map[string]any)
	if first["code"] != "prescription" || first["number_prefix"] != "REC" || first["requires_patient"] != true {
		t.Errorf("el primer tipo no es la receta esperada: %+v", first)
	}
}

// TestPublishDocumentTemplateViaAPI publica dos versiones y comprueba que la
// primera queda intacta.
func TestPublishDocumentTemplateViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	first := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta médica","body":"Rp.\n\n{{medicamentos}}","change_note":"Inicial"}`, cookie)
	if first.Code != http.StatusCreated {
		t.Fatalf("publicar v1: código = %d (%s)", first.Code, first.Body.String())
	}
	firstVersion, _ := decodeMap(t, first)["version"].(map[string]any)
	if firstVersion["version"] != float64(1) {
		t.Fatalf("la primera versión no es 1: %+v", firstVersion)
	}
	firstHash, _ := firstVersion["body_hash"].(string)
	if firstHash == "" {
		t.Error("la versión no trae el hash del cuerpo")
	}

	second := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta médica","body":"Rp.\n\n{{medicamentos}}\n\nIndicaciones: {{indicaciones}}","change_note":"Indicaciones"}`, cookie)
	if second.Code != http.StatusCreated {
		t.Fatalf("publicar v2: código = %d (%s)", second.Code, second.Body.String())
	}
	secondVersion, _ := decodeMap(t, second)["version"].(map[string]any)
	if secondVersion["version"] != float64(2) {
		t.Fatalf("la segunda versión no es 2: %+v", secondVersion)
	}

	rec := h.request(t, http.MethodGet, "/api/document-templates/prescription", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("leer la plantilla: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	versions, _ := body["versions"].([]any)
	if len(versions) != 2 {
		t.Fatalf("se esperaban 2 versiones, hay %d (%s)", len(versions), rec.Body.String())
	}
	newest, _ := versions[0].(map[string]any)
	oldest, _ := versions[1].(map[string]any)
	if newest["version"] != float64(2) || oldest["version"] != float64(1) {
		t.Errorf("el orden de las versiones es incorrecto: %+v", versions)
	}
	if oldest["body"] != "Rp.\n\n{{medicamentos}}" {
		t.Errorf("la versión 1 cambió: %q", oldest["body"])
	}
	if oldest["body_hash"] != firstHash {
		t.Errorf("el hash de la versión 1 cambió: %v", oldest["body_hash"])
	}
}

// TestDocumentTemplatesListShowsReadiness muestra cada tipo aunque todavía no
// tenga plantilla, para poder publicarla.
func TestDocumentTemplatesListShowsReadiness(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/document-templates", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("listar plantillas: código = %d (%s)", rec.Code, rec.Body.String())
	}
	items, _ := decodeMap(t, rec)["templates"].([]any)
	// 3 tipos originales + 2 nuevos de la migración 0030 (incapacity, recommendations)
	if len(items) != 5 {
		t.Fatalf("se esperaban 5 tipos, hay %d (%s)", len(items), rec.Body.String())
	}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item["has_template"] != false || item["version_count"] != float64(0) {
			t.Errorf("un tipo sin plantilla no se reporta como tal: %+v", item)
		}
	}
}

// TestCreateAndDisableDocumentTypeViaAPI cubre el alta y la desactivación sin
// borrado.
func TestCreateAndDisableDocumentTypeViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/document-types",
		`{"code":"medical_leave","name":"Incapacidad","number_prefix":"INC","requires_patient":true}`, cookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear tipo: código = %d (%s)", create.Code, create.Body.String())
	}
	created, _ := decodeMap(t, create)["type"].(map[string]any)
	if created["code"] != "medical_leave" || created["number_prefix"] != "INC" {
		t.Errorf("el tipo creado no coincide: %+v", created)
	}

	disable := h.request(t, http.MethodPost, "/api/document-types/medical_leave/disable", "", cookie)
	if disable.Code != http.StatusOK {
		t.Fatalf("desactivar tipo: código = %d (%s)", disable.Code, disable.Body.String())
	}
	disabled, _ := decodeMap(t, disable)["type"].(map[string]any)
	if disabled["enabled"] != false {
		t.Error("el tipo sigue activo después de desactivarlo")
	}

	duplicate := h.request(t, http.MethodPost, "/api/document-types",
		`{"code":"medical_leave","name":"Otra","number_prefix":"OTR"}`, cookie)
	if duplicate.Code != http.StatusConflict {
		t.Errorf("código repetido: código = %d, se esperaba %d (%s)", duplicate.Code, http.StatusConflict, duplicate.Body.String())
	}
}

// TestDocumentTemplatesRejectInvalidInput comprueba los 422 y el 404.
func TestDocumentTemplatesRejectInvalidInput(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	empty := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta","body":"   "}`, cookie)
	if empty.Code != http.StatusUnprocessableEntity {
		t.Errorf("cuerpo vacío: código = %d, se esperaba %d (%s)", empty.Code, http.StatusUnprocessableEntity, empty.Body.String())
	}
	unknown := h.request(t, http.MethodPost, "/api/document-templates/no_existe/versions",
		`{"title":"Receta","body":"texto"}`, cookie)
	if unknown.Code != http.StatusNotFound {
		t.Errorf("tipo inexistente: código = %d, se esperaba %d (%s)", unknown.Code, http.StatusNotFound, unknown.Body.String())
	}
	badCode := h.request(t, http.MethodPost, "/api/document-types",
		`{"code":"9malo","name":"Malo","number_prefix":"MAL"}`, cookie)
	if badCode.Code != http.StatusUnprocessableEntity {
		t.Errorf("código inválido: código = %d, se esperaba %d (%s)", badCode.Code, http.StatusUnprocessableEntity, badCode.Body.String())
	}
}

// TestDocumentCatalogRequiresPermission es la prueba negativa: sin
// documents.read no se lee y sin documents.manage no se administra.
func TestDocumentCatalogRequiresPermission(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Recepción","username":"recepcion","password":"Clave-Segura-3"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}
	userCookie := h.login(t, "recepcion", "Clave-Segura-3")

	if rec := h.request(t, http.MethodGet, "/api/document-types", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("leer tipos sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPost, "/api/document-types",
		`{"code":"otro","name":"Otro","number_prefix":"OTR"}`, userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("crear tipo sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta","body":"texto"}`, userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("publicar sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodGet, "/api/document-templates", "", userCookie); rec.Code != http.StatusForbidden {
		t.Errorf("listar plantillas sin permiso: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestDocumentTemplateBodyKeepsPlaceholders comprueba que el texto se guarda
// tal cual, sin que el servidor interprete los marcadores.
func TestDocumentTemplateBodyKeepsPlaceholders(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	const body = "Paciente: {{paciente.nombre}}\nDocumento: {{paciente.documento}}"
	publish := h.request(t, http.MethodPost, "/api/document-templates/prescription/versions",
		`{"title":"Receta","body":"`+strings.ReplaceAll(body, "\n", `\n`)+`"}`, cookie)
	if publish.Code != http.StatusCreated {
		t.Fatalf("publicar: código = %d (%s)", publish.Code, publish.Body.String())
	}
	version, _ := decodeMap(t, publish)["version"].(map[string]any)
	if version["body"] != body {
		t.Errorf("el cuerpo no se conservó: %q", version["body"])
	}
}
