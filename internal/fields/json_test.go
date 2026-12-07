package fields_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
)

// TestDriverSupportsJSONFunctions fija por prueba un supuesto del que depende el
// diseño: el driver puro en Go expone las funciones JSON de SQLite. Los valores
// de los campos configurables se guardan en una columna JSON y la búsqueda de
// pacientes los consulta con json_each; si el driver no las soportara, el
// filtrado tendría que resolverse en Go. Esta prueba documenta la verificación.
func TestDriverSupportsJSONFunctions(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "json.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var extracted string
	if err := db.QueryRowContext(ctx, `SELECT json_extract('{"a":"hola"}', '$.a')`).Scan(&extracted); err != nil {
		t.Fatalf("json_extract no está soportado por el driver: %v", err)
	}
	if extracted != "hola" {
		t.Errorf("json_extract devolvió %q", extracted)
	}

	rows, err := db.QueryContext(ctx, `SELECT value FROM json_each('{"a":"uno","b":"dos"}')`)
	if err != nil {
		t.Fatalf("json_each no está soportado por el driver: %v", err)
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("recorrer json_each: %v", err)
	}
	if count != 2 {
		t.Errorf("json_each devolvió %d filas, se esperaban 2", count)
	}

	var built string
	if err := db.QueryRowContext(ctx, `SELECT json_object('k', 'v')`).Scan(&built); err != nil {
		t.Fatalf("json_object no está soportado por el driver: %v", err)
	}
}
