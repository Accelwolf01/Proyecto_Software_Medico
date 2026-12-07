package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/backup"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
)

func nuevaBase(t *testing.T) (context.Context, *sql.DB, string, string) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "consultorios.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("no se pudo abrir la base de pruebas: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return ctx, db, dataDir, dbPath
}

func migracionesFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

func respaldosDe(t *testing.T, dataDir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dataDir, "backups", "backup_*.zip"))
	if err != nil {
		t.Fatalf("no se pudo listar los respaldos: %v", err)
	}
	return paths
}

func tablaExiste(t *testing.T, ctx context.Context, db *sql.DB, name string) bool {
	t.Helper()
	var found string
	err := db.QueryRowContext(ctx,
		"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&found)
	if err == sql.ErrNoRows {
		return false
	}
	if err != nil {
		t.Fatalf("no se pudo consultar sqlite_master: %v", err)
	}
	return true
}

func TestMigrarConRespaldoCreaCopiaVerificadaAntesDeMigrar(t *testing.T) {
	ctx, db, dataDir, dbPath := nuevaBase(t)
	fsys := migracionesFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})

	if err := migrarConRespaldoFS(ctx, db, dataDir, dbPath, fsys); err != nil {
		t.Fatalf("migrarConRespaldoFS() devolvió error: %v", err)
	}

	zipPaths := respaldosDe(t, dataDir)
	if len(zipPaths) != 1 {
		t.Fatalf("respaldos creados = %d, se esperaba 1", len(zipPaths))
	}
	if _, err := backup.Verify(zipPaths[0]); err != nil {
		t.Errorf("el respaldo previo no verifica: %v", err)
	}
	if !tablaExiste(t, ctx, db, "alpha") {
		t.Error("la migración no se aplicó")
	}
}

func TestMigrarConRespaldoDejaLaBaseIntactaSiLaMigracionFalla(t *testing.T) {
	ctx, db, dataDir, dbPath := nuevaBase(t)
	fsys := migracionesFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_rota.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY;",
	})

	err := migrarConRespaldoFS(ctx, db, dataDir, dbPath, fsys)
	if err == nil {
		t.Fatal("migrarConRespaldoFS() aceptó una migración inválida")
	}
	if !strings.Contains(err.Error(), "restore") {
		t.Errorf("el error no indica cómo volver atrás: %v", err)
	}

	// El respaldo se creó igual: es la red de seguridad que se promete.
	if got := len(respaldosDe(t, dataDir)); got != 1 {
		t.Errorf("respaldos creados = %d, se esperaba 1", got)
	}
	// Y el esquema quedó como estaba, sin la tabla válida a medio aplicar.
	if tablaExiste(t, ctx, db, "alpha") {
		t.Error("la migración 1 quedó aplicada pese al fallo de la 2")
	}
}

func TestMigrarConRespaldoNoHaceNadaSinPendientes(t *testing.T) {
	ctx, db, dataDir, dbPath := nuevaBase(t)
	fsys := migracionesFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})

	if err := migrarConRespaldoFS(ctx, db, dataDir, dbPath, fsys); err != nil {
		t.Fatalf("primera migración: %v", err)
	}
	before, err := os.ReadDir(filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de respaldos: %v", err)
	}

	if err := migrarConRespaldoFS(ctx, db, dataDir, dbPath, fsys); err != nil {
		t.Fatalf("segunda ejecución: %v", err)
	}
	after, err := os.ReadDir(filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de respaldos: %v", err)
	}
	if len(after) != len(before) {
		t.Errorf("se creó un respaldo sin migraciones pendientes (%d → %d)", len(before), len(after))
	}
}
