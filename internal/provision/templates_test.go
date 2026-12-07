package provision_test

import (
	"errors"
	"regexp"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
)

// simpleMarker acepta solo el marcador que el resolvedor entiende: {{clave}}.
// Una sección condicional ({{#clave}} ... {{/clave}}) se publicaría igual, pero
// fallaría al emitir porque el motor no la interpreta.
var simpleMarker = regexp.MustCompile(`^\{\{\s*[a-zA-Z][a-zA-Z0-9_]*\s*\}\}$`)

func TestEnsureStructurePublishesClinicalTemplates(t *testing.T) {
	h := newProvisionHarness(t)
	docs := documents.NewService(h.db, audit.NewWriter(h.db))

	if _, err := h.svc.EnsureStructure(h.ctx, h.actorID, "medicine"); err != nil {
		t.Fatalf("armar la estructura: %v", err)
	}

	for _, code := range []string{"prescription", "incapacity", "recommendations"} {
		_, version, err := docs.CurrentVersion(h.ctx, code)
		if err != nil {
			t.Fatalf("la plantilla %q no quedó publicada: %v", code, err)
		}
		if version.Version != 1 {
			t.Errorf("%s: versión = %d, se esperaba 1", code, version.Version)
		}
		if version.PublishedBy == 0 {
			t.Errorf("%s: la versión no tiene autor", code)
		}
		for _, marcador := range regexp.MustCompile(`\{\{[^}]*\}\}`).FindAllString(version.Body, -1) {
			if !simpleMarker.MatchString(marcador) {
				t.Errorf("%s: el marcador %q no lo entiende el resolvedor", code, marcador)
			}
		}
	}

	// Volver a asegurar no publica una segunda versión.
	if err := h.svc.EnsureClinicalTemplates(h.ctx, h.actorID, docs); err != nil {
		t.Fatalf("republicar plantillas: %v", err)
	}
	_, version, err := docs.CurrentVersion(h.ctx, "incapacity")
	if err != nil {
		t.Fatalf("leer la plantilla de incapacidad: %v", err)
	}
	if version.Version != 1 {
		t.Errorf("la republicación agregó una versión: %d", version.Version)
	}
}

// TestEnsureClinicalTemplatesAtStartup cubre la instalación que ya pasó el
// asistente: no hay médico genérico, pero sí un administrador, y las plantillas
// tienen que quedar publicadas sin volver a correr el setup.
func TestEnsureClinicalTemplatesAtStartup(t *testing.T) {
	h := newProvisionHarness(t)
	docs := documents.NewService(h.db, audit.NewWriter(h.db))

	if _, _, err := docs.CurrentVersion(h.ctx, "incapacity"); !errors.Is(err, documents.ErrTemplateNotFound) {
		t.Fatalf("la plantilla no debería existir todavía: %v", err)
	}

	if err := h.svc.EnsureClinicalTemplatesAtStartup(h.ctx, docs); err != nil {
		t.Fatalf("publicar plantillas al arrancar: %v", err)
	}

	for _, code := range []string{"prescription", "incapacity", "recommendations"} {
		if _, _, err := docs.CurrentVersion(h.ctx, code); err != nil {
			t.Errorf("la plantilla %q no quedó publicada: %v", code, err)
		}
	}
}
