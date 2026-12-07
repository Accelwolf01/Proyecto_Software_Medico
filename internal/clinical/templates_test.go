package clinical

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// newTemplateService arma el servicio de plantillas de atención sobre la misma
// base migrada que usan las pruebas clínicas y con el reloj fijo.
func newTemplateService(t *testing.T) (context.Context, *sql.DB, *TemplateService) {
	t.Helper()
	ctx, db, _ := newClinicalService(t)
	svc := NewTemplateService(db, audit.NewWriter(db))
	svc.now = func() time.Time { return fixedNow }
	return ctx, db, svc
}

// TestTemplateForSpecialtyReturnsSeededSections: la plantilla de una especialidad
// sembrada trae las secciones generales, en orden.
func TestTemplateForSpecialtyReturnsSeededSections(t *testing.T) {
	ctx, _, svc := newTemplateService(t)

	tmpl, err := svc.TemplateForSpecialty(ctx, "medicine")
	if err != nil {
		t.Fatalf("leer la plantilla de medicina: %v", err)
	}
	if tmpl.Template.SpecialtyCode != "medicine" {
		t.Errorf("specialty_code = %q, se esperaba medicine", tmpl.Template.SpecialtyCode)
	}
	if tmpl.Template.Name != "Medicina general" {
		t.Errorf("name = %q, se esperaba Medicina general", tmpl.Template.Name)
	}
	if !tmpl.Template.Enabled {
		t.Error("la plantilla sembrada debería estar habilitada")
	}
	want := []string{
		SectionMotivo, SectionCurrentIllness, SectionBackground,
		SectionBloodPressure, SectionTemperature, SectionWeight, SectionHeight,
		SectionPhysicalExam, SectionDiagnosis, SectionPlan, SectionRecommendations,
	}
	if len(tmpl.Fields) != len(want) {
		t.Fatalf("se esperaban %d secciones, se obtuvieron %d", len(want), len(tmpl.Fields))
	}
	for i, field := range tmpl.Fields {
		if field.Key != want[i] {
			t.Errorf("posición %d: key = %q, se esperaba %q", i, field.Key, want[i])
		}
		if field.Position != i {
			t.Errorf("posición %d: position = %d, se esperaba %d", i, field.Position, i)
		}
		if field.Label == "" {
			t.Errorf("posición %d: la sección quedó sin etiqueta", i)
		}
	}
}

// TestTemplateForSpecialtyUnknownOrMissing: pedir la plantilla de una especialidad
// inexistente o de una sin plantilla devuelve ErrTemplateNotFound.
func TestTemplateForSpecialtyUnknownOrMissing(t *testing.T) {
	ctx, db, svc := newTemplateService(t)

	t.Run("especialidad inexistente", func(t *testing.T) {
		if _, err := svc.TemplateForSpecialty(ctx, "cardiology"); !errors.Is(err, ErrTemplateNotFound) {
			t.Fatalf("err = %v, se esperaba ErrTemplateNotFound", err)
		}
	})

	t.Run("especialidad sin plantilla", func(t *testing.T) {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO specialties (code, label, enabled, updated_at) VALUES (?, ?, ?, ?)",
			"cardiology", "Cardiología", 0, stamp(fixedNow)); err != nil {
			t.Fatalf("sembrar la especialidad sin plantilla: %v", err)
		}
		if _, err := svc.TemplateForSpecialty(ctx, "cardiology"); !errors.Is(err, ErrTemplateNotFound) {
			t.Fatalf("err = %v, se esperaba ErrTemplateNotFound", err)
		}
	})
}

// TestSetTemplateFieldsReplacesAndValidates: fijar secciones reemplaza las que
// había, las guarda en orden de posición y las devuelve en la lectura.
func TestSetTemplateFieldsReplacesAndValidates(t *testing.T) {
	ctx, db, svc := newTemplateService(t)
	userID := seedUser(t, ctx, db, "ana")

	fields := []TemplateFieldInput{
		{Key: "motivo", Label: "Motivo", FieldType: "textarea", Position: 2},
		{Key: "peso", Label: "Peso", FieldType: "number", Position: 0},
		{Key: "talla", Label: "Talla", FieldType: "number", Position: 1},
	}
	got, err := svc.SetTemplateFields(ctx, userID, "medicine", fields)
	if err != nil {
		t.Fatalf("fijar las secciones: %v", err)
	}
	if len(got.Fields) != len(fields) {
		t.Fatalf("se esperaban %d secciones, se obtuvieron %d", len(fields), len(got.Fields))
	}
	wantOrder := []string{"peso", "talla", "motivo"}
	for i, field := range got.Fields {
		if field.Key != wantOrder[i] {
			t.Errorf("posición %d: key = %q, se esperaba %q", i, field.Key, wantOrder[i])
		}
	}

	// La lectura por especialidad devuelve lo mismo, ya reemplazado.
	tmpl, err := svc.TemplateForSpecialty(ctx, "medicine")
	if err != nil {
		t.Fatalf("releer la plantilla: %v", err)
	}
	if len(tmpl.Fields) != len(fields) {
		t.Fatalf("la relectura trajo %d secciones, se esperaban %d", len(tmpl.Fields), len(fields))
	}
	for i, field := range tmpl.Fields {
		if field.Key != wantOrder[i] {
			t.Errorf("relectura posición %d: key = %q, se esperaba %q", i, field.Key, wantOrder[i])
		}
	}
	// Las secciones base anteriores ya no están.
	for _, field := range tmpl.Fields {
		for _, base := range []string{SectionMotivo, SectionFindings, SectionDiagnosis, SectionPlan} {
			if field.Key == base {
				t.Errorf("la sección base %q sobrevivió al reemplazo", base)
			}
		}
	}
}

// TestSetTemplateFieldsRejectsInvalidInput: una clave mal formada, un tipo
// desconocido, una etiqueta vacía o claves repetidas se rechazan sin tocar la
// plantilla.
func TestSetTemplateFieldsRejectsInvalidInput(t *testing.T) {
	ctx, db, svc := newTemplateService(t)
	userID := seedUser(t, ctx, db, "ana")

	cases := []struct {
		name   string
		fields []TemplateFieldInput
	}{
		{"clave inválida", []TemplateFieldInput{{Key: "Mala Clave", Label: "X", FieldType: "text"}}},
		{"tipo inválido", []TemplateFieldInput{{Key: "peso", Label: "Peso", FieldType: "color"}}},
		{"etiqueta vacía", []TemplateFieldInput{{Key: "peso", Label: "  ", FieldType: "text"}}},
		{"claves duplicadas", []TemplateFieldInput{
			{Key: "peso", Label: "Peso", FieldType: "number"},
			{Key: "peso", Label: "Peso otra vez", FieldType: "number"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.SetTemplateFields(ctx, userID, "medicine", tc.fields); !errors.Is(err, ErrInvalidTemplate) {
				t.Fatalf("err = %v, se esperaba ErrInvalidTemplate", err)
			}
		})
	}
}

// TestSetTemplateFieldsCreatesMissingTemplate: una especialidad existente sin
// plantilla todavía se crea al fijarle secciones, tomando su etiqueta como
// nombre.
func TestSetTemplateFieldsCreatesMissingTemplate(t *testing.T) {
	ctx, db, svc := newTemplateService(t)
	userID := seedUser(t, ctx, db, "ana")

	if _, err := db.ExecContext(ctx,
		"INSERT INTO specialties (code, label, enabled, updated_at) VALUES (?, ?, ?, ?)",
		"cardiology", "Cardiología", 0, stamp(fixedNow)); err != nil {
		t.Fatalf("sembrar la especialidad: %v", err)
	}

	got, err := svc.SetTemplateFields(ctx, userID, "cardiology", []TemplateFieldInput{
		{Key: "motivo", Label: "Motivo", FieldType: "textarea", Position: 0},
	})
	if err != nil {
		t.Fatalf("fijar las secciones de la especialidad nueva: %v", err)
	}
	if got.Template.SpecialtyCode != "cardiology" {
		t.Errorf("specialty_code = %q, se esperaba cardiology", got.Template.SpecialtyCode)
	}
	if got.Template.Name != "Cardiología" {
		t.Errorf("name = %q, se esperaba la etiqueta de la especialidad", got.Template.Name)
	}
	if len(got.Fields) != 1 || got.Fields[0].Key != "motivo" {
		t.Fatalf("la plantilla creada no trae la sección esperada: %+v", got.Fields)
	}
}

// TestSetTemplateFieldsRejectsUnknownSpecialty: no se puede fijar la plantilla de
// una especialidad que no existe.
func TestSetTemplateFieldsRejectsUnknownSpecialty(t *testing.T) {
	ctx, db, svc := newTemplateService(t)
	userID := seedUser(t, ctx, db, "ana")

	if _, err := svc.SetTemplateFields(ctx, userID, "cardiology",
		[]TemplateFieldInput{{Key: "peso", Label: "Peso", FieldType: "text"}}); !errors.Is(err, ErrTemplateNotFound) {
		t.Fatalf("err = %v, se esperaba ErrTemplateNotFound", err)
	}
}
