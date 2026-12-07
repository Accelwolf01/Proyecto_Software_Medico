package migrate_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
)

func newDB(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base de pruebas: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return ctx, db
}

func mapFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

func appliedVersions(t *testing.T, ctx context.Context, db *sql.DB) []int64 {
	t.Helper()
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		t.Fatalf("no se pudo leer schema_migrations: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var versions []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("no se pudo leer una versión: %v", err)
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo recorrer schema_migrations: %v", err)
	}
	return versions
}

func tableExists(t *testing.T, ctx context.Context, db *sql.DB, name string) bool {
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

func TestRunAppliesMigrationsInOrder(t *testing.T) {
	ctx, db := newDB(t)
	fsys := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
	})

	if err := migrate.Run(ctx, db, fsys); err != nil {
		t.Fatalf("Run() devolvió error: %v", err)
	}

	if got, want := appliedVersions(t, ctx, db), []int64{1, 2}; !equalInt64(got, want) {
		t.Errorf("versiones aplicadas = %v, se esperaba %v", got, want)
	}
	if !tableExists(t, ctx, db, "alpha") || !tableExists(t, ctx, db, "beta") {
		t.Error("no se crearon las tablas de las migraciones")
	}
}

func TestRunIsIdempotent(t *testing.T) {
	ctx, db := newDB(t)
	fsys := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
	})

	if err := migrate.Run(ctx, db, fsys); err != nil {
		t.Fatalf("primera Run() devolvió error: %v", err)
	}
	if err := migrate.Run(ctx, db, fsys); err != nil {
		t.Fatalf("segunda Run() devolvió error: %v", err)
	}

	if got, want := appliedVersions(t, ctx, db), []int64{1, 2}; !equalInt64(got, want) {
		t.Errorf("versiones aplicadas tras dos ejecuciones = %v, se esperaba %v", got, want)
	}
}

func TestRunRefusesOutOfOrder(t *testing.T) {
	ctx, db := newDB(t)

	// Primero se aplican la 1 y la 3: todavía no existe la 2.
	first := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0003_gamma.sql": "CREATE TABLE gamma (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, first); err != nil {
		t.Fatalf("Run() inicial devolvió error: %v", err)
	}

	// Aparece una migración intermedia (la 2). Ya existe una versión mayor
	// aplicada, así que aplicarla dejaría un hueco: hay que rechazarla.
	second := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
		"0003_gamma.sql": "CREATE TABLE gamma (id INTEGER PRIMARY KEY);",
	})
	err := migrate.Run(ctx, db, second)
	if err == nil {
		t.Fatal("Run() aceptó una migración fuera de orden")
	}
	if !strings.Contains(err.Error(), "fuera de orden") {
		t.Errorf("el error no describe el problema de orden: %v", err)
	}
	if tableExists(t, ctx, db, "beta") {
		t.Error("la migración fuera de orden se aplicó de todos modos")
	}
	if got, want := appliedVersions(t, ctx, db), []int64{1, 3}; !equalInt64(got, want) {
		t.Errorf("versiones aplicadas = %v, se esperaba %v", got, want)
	}
}

func TestRunRejectsChangedMigration(t *testing.T) {
	ctx, db := newDB(t)

	original := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, original); err != nil {
		t.Fatalf("Run() inicial devolvió error: %v", err)
	}

	// El mismo número de versión con contenido distinto: la base ya quedó
	// construida con el contenido anterior, así que hay que rechazarlo.
	changed := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY, note TEXT);",
	})
	if err := migrate.Run(ctx, db, changed); err == nil {
		t.Fatal("Run() aceptó una migración ya aplicada con contenido distinto")
	}
}

func TestRunRejectsDuplicateVersions(t *testing.T) {
	ctx, db := newDB(t)
	fsys := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0001_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, fsys); err == nil {
		t.Fatal("Run() aceptó dos migraciones con la misma versión")
	}
}

func TestRunRejectsMissingAppliedMigration(t *testing.T) {
	ctx, db := newDB(t)

	complete := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, complete); err != nil {
		t.Fatalf("Run() inicial devolvió error: %v", err)
	}

	// Desaparece el archivo de una migración ya aplicada: la base no puede
	// quedarse sin saber de dónde salió.
	incomplete := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, incomplete); err == nil {
		t.Fatal("Run() aceptó la desaparición de una migración aplicada")
	}
}

func TestRunWithNoMigrationsIsNoop(t *testing.T) {
	ctx, db := newDB(t)
	if err := migrate.Run(ctx, db, mapFS(nil)); err != nil {
		t.Fatalf("Run() sin migraciones devolvió error: %v", err)
	}
	if got := appliedVersions(t, ctx, db); len(got) != 0 {
		t.Errorf("versiones aplicadas = %v, se esperaba vacío", got)
	}
}

func TestRunRollsBackEveryPendingMigrationOnFailure(t *testing.T) {
	ctx, db := newDB(t)

	base := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, base); err != nil {
		t.Fatalf("Run() inicial devolvió error: %v", err)
	}

	// La 3 falla a propósito. La 2 es válida, pero comparte la transacción: si
	// quedara aplicada, la base terminaría a medio migrar.
	broken := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
		"0003_gamma.sql": "CREATE TABLE gamma (id INTEGER PRIMARY KEY;",
	})
	err := migrate.Run(ctx, db, broken)
	if err == nil {
		t.Fatal("Run() aceptó una migración con SQL inválido")
	}
	if !strings.Contains(err.Error(), "migración 3") {
		t.Errorf("el error no identifica la migración que falló: %v", err)
	}

	if got, want := appliedVersions(t, ctx, db), []int64{1}; !equalInt64(got, want) {
		t.Errorf("versiones aplicadas = %v, se esperaba solo la 1 (rollback total)", got)
	}
	if tableExists(t, ctx, db, "beta") {
		t.Error("la migración 2 quedó aplicada pese al fallo de la 3")
	}
	if tableExists(t, ctx, db, "gamma") {
		t.Error("la tabla de la migración fallida quedó creada")
	}
}

func TestPendingListsOnlyUnappliedVersions(t *testing.T) {
	ctx, db := newDB(t)

	first := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
	})
	if err := migrate.Run(ctx, db, first); err != nil {
		t.Fatalf("Run() inicial devolvió error: %v", err)
	}

	next := mapFS(map[string]string{
		"0001_alpha.sql": "CREATE TABLE alpha (id INTEGER PRIMARY KEY);",
		"0002_beta.sql":  "CREATE TABLE beta (id INTEGER PRIMARY KEY);",
		"0003_gamma.sql": "CREATE TABLE gamma (id INTEGER PRIMARY KEY);",
	})
	got, err := migrate.Pending(ctx, db, next)
	if err != nil {
		t.Fatalf("Pending() devolvió error: %v", err)
	}
	if want := []int64{2, 3}; !equalInt64(got, want) {
		t.Errorf("Pending() = %v, se esperaba %v", got, want)
	}
	if tableExists(t, ctx, db, "beta") {
		t.Error("Pending() aplicó la migración 2 en lugar de solo listarla")
	}

	// Sin pendientes, Pending no devuelve nada y Run no hace trabajo.
	got, err = migrate.Pending(ctx, db, first)
	if err != nil {
		t.Fatalf("Pending() sin pendientes devolvió error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Pending() sin pendientes = %v, se esperaba vacío", got)
	}
}

func equalInt64(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
