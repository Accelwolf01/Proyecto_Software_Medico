package catalog_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

func newService(t *testing.T) (context.Context, *sql.DB, *catalog.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return ctx, db, catalog.NewService(db, audit.NewWriter(db))
}

func TestSpecialtiesAreSeeded(t *testing.T) {
	ctx, _, svc := newService(t)

	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("listar especialidades: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("se esperaban 2 especialidades, se obtuvieron %d", len(list))
	}
}

// TestSetSpecialtyEnabledTogglesInstallation: la especialidad se activa por
// instalación; activar odontología la deja disponible y desactivarla la oculta.
func TestSetSpecialtyEnabledTogglesInstallation(t *testing.T) {
	ctx, _, svc := newService(t)

	if _, err := svc.SetEnabled(ctx, 0, "dentistry", true); err != nil {
		t.Fatalf("activar odontología: %v", err)
	}
	enabled, err := svc.Enabled(ctx)
	if err != nil {
		t.Fatalf("listar activas: %v", err)
	}
	found := false
	for _, sp := range enabled {
		if sp.Code == "dentistry" {
			found = true
		}
	}
	if !found {
		t.Error("odontología no aparece entre las especialidades activas")
	}

	if _, err := svc.SetEnabled(ctx, 0, "dentistry", false); err != nil {
		t.Fatalf("desactivar odontología: %v", err)
	}
	enabled, _ = svc.Enabled(ctx)
	for _, sp := range enabled {
		if sp.Code == "dentistry" {
			t.Error("odontología sigue activa tras desactivarla")
		}
	}
}

func TestUnknownSpecialtyIsRejected(t *testing.T) {
	ctx, _, svc := newService(t)

	if _, err := svc.SetEnabled(ctx, 0, "inexistente", true); err == nil {
		t.Error("se aceptó una especialidad que no existe")
	}
}

// TestCreateSpecialtyStartsWithGeneralTemplate: una especialidad propia entra
// activa y con la plantilla general copiada. Sin secciones no podría documentar
// una atención el mismo día que se crea.
func TestCreateSpecialtyStartsWithGeneralTemplate(t *testing.T) {
	ctx, db, svc := newService(t)

	created, err := svc.Create(ctx, 0, "ginecologia", "Ginecología y obstetricia")
	if err != nil {
		t.Fatalf("crear especialidad: %v", err)
	}
	if !created.Enabled {
		t.Error("la especialidad nueva debería entrar activa")
	}

	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("listar especialidades: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("se esperaban 3 especialidades, se obtuvieron %d", len(list))
	}

	var campos int
	if err := db.QueryRow(`SELECT COUNT(*) FROM encounter_template_fields f
		JOIN encounter_templates t ON t.id = f.template_id
		WHERE t.specialty_code = 'ginecologia'`).Scan(&campos); err != nil {
		t.Fatalf("contar secciones: %v", err)
	}
	if campos != 11 {
		t.Errorf("la plantilla nueva tiene %d secciones, se esperaban las 11 generales", campos)
	}
}

func TestCreateSpecialtyRejectsDuplicateAndBadCode(t *testing.T) {
	ctx, _, svc := newService(t)

	if _, err := svc.Create(ctx, 0, "medicine", "Medicina otra vez"); !errors.Is(err, catalog.ErrSpecialtyExists) {
		t.Errorf("código repetido: err = %v, se esperaba ErrSpecialtyExists", err)
	}

	for _, code := range []string{"", "Gine cología", "9lives", "con-espacios"} {
		if _, err := svc.Create(ctx, 0, code, "Nombre"); !errors.Is(err, catalog.ErrInvalidSpecialty) {
			t.Errorf("código %q: err = %v, se esperaba ErrInvalidSpecialty", code, err)
		}
	}

	if _, err := svc.Create(ctx, 0, "valido", "  "); !errors.Is(err, catalog.ErrInvalidSpecialty) {
		t.Errorf("nombre vacío: err = %v, se esperaba ErrInvalidSpecialty", err)
	}
}
