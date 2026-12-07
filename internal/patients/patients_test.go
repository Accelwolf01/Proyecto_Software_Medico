package patients_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

func newServices(t *testing.T) (context.Context, *patients.Service, *fields.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "patients.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	auditor := audit.NewWriter(db)
	return ctx, patients.NewService(db, fields.NewService(db, auditor), auditor), fields.NewService(db, auditor)
}

func TestCreateAndGetPatient(t *testing.T) {
	ctx, svc, _ := newServices(t)

	created, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana María Ríos", DocumentType: "CC", DocumentNumber: "10203040", Phone: "300 555 0000"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("el paciente quedó sin identificador")
	}

	got, err := svc.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("leer paciente: %v", err)
	}
	if got.FullName != "Ana María Ríos" || got.DocumentNumber != "10203040" {
		t.Errorf("datos mal guardados: %+v", got)
	}
}

func TestDocumentNumberMustBeUnique(t *testing.T) {
	ctx, svc, _ := newServices(t)

	if _, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana", DocumentNumber: "10203040"}); err != nil {
		t.Fatalf("crear el primer paciente: %v", err)
	}
	_, err := svc.Create(ctx, 0, patients.Input{FullName: "Otra Ana", DocumentNumber: "10203040"})
	if err == nil {
		t.Fatal("se aceptaron dos pacientes con el mismo documento")
	}
}

// TestDisableFieldPreservesPatientValue es la prueba negativa obligatoria:
// deshabilitar un campo del catálogo no puede borrar el valor ya cargado en la
// ficha de un paciente. Un cambio de configuración no es una pérdida de datos.
func TestDisableFieldPreservesPatientValue(t *testing.T) {
	ctx, svc, fieldSvc := newServices(t)

	field, err := fieldSvc.Create(ctx, 0, fields.CreateInput{Key: "segundo_telefono", Label: "Segundo teléfono", Type: fields.TypePhone})
	if err != nil {
		t.Fatalf("crear el campo: %v", err)
	}

	patient, err := svc.Create(ctx, 0, patients.Input{
		FullName:    "Ana María Ríos",
		FieldValues: map[string]string{"segundo_telefono": "300 555 0000"},
	})
	if err != nil {
		t.Fatalf("crear paciente con el campo: %v", err)
	}

	if err := fieldSvc.Disable(ctx, 0, field.ID); err != nil {
		t.Fatalf("deshabilitar el campo: %v", err)
	}

	// La ficha se edita después con los campos vigentes, que ya no incluyen el
	// campo deshabilitado.
	if _, err := svc.Update(ctx, 0, patient.ID, patients.Input{
		FullName:    "Ana María Ríos",
		Phone:       "301 000 0000",
		FieldValues: map[string]string{},
	}); err != nil {
		t.Fatalf("editar el paciente: %v", err)
	}

	got, err := svc.Get(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer paciente: %v", err)
	}
	if got.FieldValues["segundo_telefono"] != "300 555 0000" {
		t.Errorf("el valor del campo deshabilitado se perdió: %+v", got.FieldValues)
	}
}

func TestSearchByNameDocumentAndConfiguredField(t *testing.T) {
	ctx, svc, fieldSvc := newServices(t)

	if _, err := fieldSvc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText}); err != nil {
		t.Fatalf("crear el campo: %v", err)
	}
	if _, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana Ríos", DocumentNumber: "10203040", FieldValues: map[string]string{"eps": "Sura"}}); err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	if _, err := svc.Create(ctx, 0, patients.Input{FullName: "Carlos Pérez", DocumentNumber: "55667788"}); err != nil {
		t.Fatalf("crear paciente: %v", err)
	}

	cases := map[string]string{
		"por nombre":    "Ríos",
		"por documento": "55667788",
		"por campo":     "Sura",
	}
	for name, query := range cases {
		got, err := svc.List(ctx, patients.ListQuery{Query: query})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != 1 {
			t.Errorf("%s (%q): se esperaba 1 resultado, se obtuvieron %d", name, query, len(got))
		}
	}
}

func TestDisabledPatientLeavesDefaultList(t *testing.T) {
	ctx, svc, _ := newServices(t)

	patient, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana Ríos"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	if err := svc.Disable(ctx, 0, patient.ID); err != nil {
		t.Fatalf("deshabilitar paciente: %v", err)
	}

	list, err := svc.List(ctx, patients.ListQuery{})
	if err != nil {
		t.Fatalf("listar: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("el paciente deshabilitado sigue en la lista: %+v", list)
	}

	all, err := svc.List(ctx, patients.ListQuery{IncludeDisabled: true})
	if err != nil {
		t.Fatalf("listar con deshabilitados: %v", err)
	}
	if len(all) != 1 {
		t.Errorf("el paciente deshabilitado desapareció por completo: %d", len(all))
	}
}
