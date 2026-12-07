package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// TestEvaluateIntegrity fija la semántica del veredicto de integridad sin
// depender de un archivo real: SQLite devuelve "ok" cuando todo está bien y una
// o más filas descriptivas cuando detecta corrupción.
func TestEvaluateIntegrity(t *testing.T) {
	tests := []struct {
		name    string
		results []string
		wantErr bool
	}{
		{name: "resultado sano", results: []string{"ok"}, wantErr: false},
		{name: "resultado sano en mayúsculas", results: []string{"OK"}, wantErr: false},
		{name: "sin resultados", results: nil, wantErr: true},
		{name: "corrupción detectada", results: []string{"*** in database main ***", "Page 3 is never used"}, wantErr: true},
		{name: "ok seguido de error", results: []string{"ok", "row missing"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := evaluateIntegrity(tt.results)
			if (err != nil) != tt.wantErr {
				t.Fatalf("evaluateIntegrity(%q) error = %v, wantErr = %v", tt.results, err, tt.wantErr)
			}
		})
	}
}

// TestOpenConfiguresDurability verifica que la conexión quede con la
// configuración que protege la base ante un corte de energía: modo WAL y
// sincronización completa.
func TestOpenConfiguresDurability(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t, ctx)

	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("no se pudo consultar journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, se esperaba %q", journalMode, "wal")
	}

	var synchronous int
	if err := db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("no se pudo consultar synchronous: %v", err)
	}
	if synchronous != 2 { // 2 = FULL
		t.Errorf("synchronous = %d, se esperaba 2 (FULL)", synchronous)
	}

	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("no se pudo consultar foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("foreign_keys = %d, se esperaba 1 (activadas)", foreignKeys)
	}
}

// TestOpenCreatesDatabaseFile comprueba que el arranque crea el archivo y que la
// base pasa la verificación de integridad.
func TestOpenCreatesDatabaseFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "app.db")

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() devolvió error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no se creó el archivo de base de datos: %v", err)
	}
	if err := IntegrityCheck(ctx, db); err != nil {
		t.Fatalf("IntegrityCheck() en una base recién creada devolvió error: %v", err)
	}
}

// TestOpenCreatesParentDirectory exige que Open cree el directorio contenedor,
// porque un usuario no técnico no debería tener que crearlo a mano.
func TestOpenCreatesParentDirectory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "dir", "app.db")

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() devolvió error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no se creó el archivo de base de datos: %v", err)
	}
}

// TestOpenRejectsNonDatabaseFile exige que el arranque falle de forma explícita
// cuando el archivo no es una base SQLite válida, en lugar de continuar y
// escribir encima de datos que no reconoce.
func TestOpenRejectsNonDatabaseFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "app.db")

	garbage := make([]byte, 4096)
	for i := range garbage {
		garbage[i] = byte('a' + (i % 26))
	}
	if err := os.WriteFile(path, garbage, 0o600); err != nil {
		t.Fatalf("no se pudo preparar el archivo inválido: %v", err)
	}

	db, err := Open(ctx, path)
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("Open() aceptó un archivo que no es una base SQLite")
	}
}

func openTemp(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open() devolvió error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
