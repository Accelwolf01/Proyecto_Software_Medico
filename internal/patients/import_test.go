package patients_test

import (
	"strings"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// TestPreviewImportDetectsDuplicatesAgainstRegistry verifica que la
// previsualización marque como duplicada una fila cuyo documento ya existe en el
// padrón, sin escribir nada todavía.
func TestPreviewImportDetectsDuplicatesAgainstRegistry(t *testing.T) {
	ctx, svc, _ := newServices(t)

	if _, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana Ríos", DocumentNumber: "10203040"}); err != nil {
		t.Fatalf("crear paciente existente: %v", err)
	}

	csv := "nombre;documento;telefono\nAna Ríos;10203040;300\nCarlos Pérez;55667788;301\n"
	preview, err := svc.PreviewImport(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatalf("previsualizar: %v", err)
	}
	if len(preview.Rows) != 2 {
		t.Fatalf("se esperaban 2 filas, se obtuvieron %d", len(preview.Rows))
	}
	if preview.Rows[0].Valid() {
		t.Error("la fila con documento repetido no fue marcada como bloqueada")
	}
	if !preview.Rows[1].Valid() {
		t.Errorf("la fila nueva fue marcada como bloqueada: %+v", preview.Rows[1].Problems)
	}
}

// TestConfirmImportDoesNotCreateDuplicate es la prueba negativa obligatoria: la
// confirmación no puede crear un paciente si el documento ya existe, ni siquiera
// cuando la fila llegó validada desde la previsualización.
func TestConfirmImportDoesNotCreateDuplicate(t *testing.T) {
	ctx, svc, _ := newServices(t)

	if _, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana Ríos", DocumentNumber: "10203040"}); err != nil {
		t.Fatalf("crear paciente existente: %v", err)
	}

	csv := "nombre;documento\nAna Ríos;10203040\nCarlos Pérez;55667788\n"
	preview, err := svc.PreviewImport(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatalf("previsualizar: %v", err)
	}
	result, err := svc.ConfirmImport(ctx, 0, preview.Rows)
	if err != nil {
		t.Fatalf("confirmar: %v", err)
	}
	if result.Created != 1 {
		t.Errorf("se esperaba crear 1 paciente, se crearon %d", result.Created)
	}
	if result.Skipped != 1 {
		t.Errorf("se esperaba omitir 1 duplicado, se omitieron %d", result.Skipped)
	}

	list, err := svc.List(ctx, patients.ListQuery{IncludeDisabled: true})
	if err != nil {
		t.Fatalf("listar: %v", err)
	}
	seen := map[string]int{}
	for _, p := range list {
		seen[p.DocumentNumber]++
	}
	if seen["10203040"] != 1 {
		t.Errorf("el documento 10203040 quedó %d veces", seen["10203040"])
	}
}

func TestImportMapsExtraColumnsToConfiguredFields(t *testing.T) {
	ctx, svc, fieldSvc := newServices(t)

	if _, err := fieldSvc.Create(ctx, 0, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText}); err != nil {
		t.Fatalf("crear el campo: %v", err)
	}

	csv := "nombre,documento,eps\nAna Ríos,10203040,Sura\n"
	preview, err := svc.PreviewImport(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatalf("previsualizar: %v", err)
	}
	if len(preview.Rows) != 1 {
		t.Fatalf("se esperaba 1 fila, se obtuvieron %d", len(preview.Rows))
	}
	if preview.Rows[0].FieldValues["eps"] != "Sura" {
		t.Errorf("la columna extra no se mapeó al campo configurado: %+v", preview.Rows[0].FieldValues)
	}
}

func TestImportRejectsRowWithoutName(t *testing.T) {
	ctx, svc, _ := newServices(t)

	csv := "nombre;documento\n;10203040\n"
	preview, err := svc.PreviewImport(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatalf("previsualizar: %v", err)
	}
	if len(preview.Rows) != 1 || preview.Rows[0].Valid() {
		t.Error("una fila sin nombre no fue rechazada")
	}
}
