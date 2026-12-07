package fields_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// newService abre una base migrada y devuelve el servicio de campos.
func newService(t *testing.T) (context.Context, *sql.DB, *fields.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "fields.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return ctx, db, fields.NewService(db, audit.NewWriter(db))
}

func TestCreateFieldAssignsIncreasingOrder(t *testing.T) {
	ctx, _, svc := newService(t)

	first, err := svc.Create(ctx, 0, fields.CreateInput{Key: "segundo_telefono", Label: "Segundo teléfono", Type: fields.TypePhone})
	if err != nil {
		t.Fatalf("crear el primer campo: %v", err)
	}
	second, err := svc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText})
	if err != nil {
		t.Fatalf("crear el segundo campo: %v", err)
	}
	if second.Position <= first.Position {
		t.Errorf("el orden no es creciente: primero=%d, segundo=%d", first.Position, second.Position)
	}
}

func TestFieldKeyMustBeUnique(t *testing.T) {
	ctx, _, svc := newService(t)

	if _, err := svc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText}); err != nil {
		t.Fatalf("crear el campo: %v", err)
	}
	_, err := svc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "Otra EPS", Type: fields.TypeText})
	if err == nil {
		t.Fatal("se aceptó una clave de campo repetida")
	}
}

func TestReservedKeyIsRejected(t *testing.T) {
	ctx, _, svc := newService(t)

	if _, err := svc.Create(ctx, 0, fields.CreateInput{Key: "phone", Label: "Teléfono", Type: fields.TypePhone}); err == nil {
		t.Error("se aceptó una clave reservada por la ficha del paciente")
	}
}

func TestReorderChangesPresentationOrder(t *testing.T) {
	ctx, _, svc := newService(t)

	a, _ := svc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText})
	b, _ := svc.Create(ctx, 0, fields.CreateInput{Key: "segundo_telefono", Label: "Segundo teléfono", Type: fields.TypePhone})

	if err := svc.Reorder(ctx, 0, []int64{b.ID, a.ID}); err != nil {
		t.Fatalf("reordenar: %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("listar: %v", err)
	}
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("el orden no cambió: %+v", list)
	}
}

// TestDisableKeepsFieldButRemovesItFromActive: deshabilitar nunca elimina la
// definición; el campo deja de ofrecerse y se conserva para no perder los
// valores ya cargados en las fichas existentes.
func TestDisableKeepsFieldButRemovesItFromActive(t *testing.T) {
	ctx, db, svc := newService(t)

	created, err := svc.Create(ctx, 0, fields.CreateInput{Key: "segundo_telefono", Label: "Segundo teléfono", Type: fields.TypePhone})
	if err != nil {
		t.Fatalf("crear el campo: %v", err)
	}
	if err := svc.Disable(ctx, 0, created.ID); err != nil {
		t.Fatalf("deshabilitar: %v", err)
	}

	active, err := svc.Active(ctx)
	if err != nil {
		t.Fatalf("listar activos: %v", err)
	}
	for _, f := range active {
		if f.ID == created.ID {
			t.Error("el campo deshabilitado sigue apareciendo entre los activos")
		}
	}

	all, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("listar todos: %v", err)
	}
	found := false
	for _, f := range all {
		if f.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("el campo deshabilitado desapareció del catálogo: se eliminó en lugar de deshabilitarse")
	}

	var raw string
	if err := db.QueryRowContext(ctx, "SELECT disabled_at FROM field_defs WHERE id = ?", created.ID).Scan(&raw); err != nil {
		t.Fatalf("la fila del campo no existe: %v", err)
	}
}

func TestValueEncodeDecodeRoundTrip(t *testing.T) {
	encoded, err := fields.EncodeValues(map[string]string{"segundo_telefono": "300 555 0000", "eps": "Sura"})
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	decoded, err := fields.DecodeValues(encoded)
	if err != nil {
		t.Fatalf("decodificar: %v", err)
	}
	if decoded["segundo_telefono"] != "300 555 0000" || decoded["eps"] != "Sura" {
		t.Errorf("el viaje de ida y vuelta perdió datos: %+v", decoded)
	}
}
