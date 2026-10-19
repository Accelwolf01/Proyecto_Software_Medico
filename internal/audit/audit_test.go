package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// newAuditDB abre una base temporal con el esquema completo aplicado, para que
// las pruebas ejerciten la tabla audit_log real con sus disparadores.
func newAuditDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return db
}

// fixedWriter construye un Writer con reloj fijo para que la marca de tiempo
// sea determinista; la marca la pone siempre el servidor.
func fixedWriter(t *testing.T, db *sql.DB) (*Writer, time.Time) {
	t.Helper()
	w := NewWriter(db)
	when := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return when }
	return w, when
}

func TestRecordStampsServerTime(t *testing.T) {
	db := newAuditDB(t)
	w, when := fixedWriter(t, db)
	ctx := context.Background()

	// Un actor debe existir: audit_log referencia users por clave foránea.
	result, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		"ana", "Ana", "hash", when.Format(time.RFC3339Nano), when.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("no se pudo preparar el usuario: %v", err)
	}
	actorID, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id del usuario: %v", err)
	}

	entry := Entry{
		ActorID:    actorID,
		Action:     "user.create",
		EntityType: "user",
		EntityID:   "7",
		AfterHash:  HashState(map[string]string{"username": "ana"}),
		Details:    `{"username":"ana"}`,
	}
	if err := w.Record(ctx, entry); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	var occurredAt, action, entityType, entityID, afterHash string
	var storedActor sql.NullInt64
	err = db.QueryRowContext(ctx,
		"SELECT occurred_at, actor_id, action, entity_type, entity_id, after_hash FROM audit_log ORDER BY id DESC LIMIT 1").
		Scan(&occurredAt, &storedActor, &action, &entityType, &entityID, &afterHash)
	if err != nil {
		t.Fatalf("no se pudo leer la fila de auditoría: %v", err)
	}

	if occurredAt != when.Format(time.RFC3339Nano) {
		t.Errorf("occurred_at = %q, se esperaba la marca del servidor %q", occurredAt, when.Format(time.RFC3339Nano))
	}
	if !storedActor.Valid || storedActor.Int64 != actorID {
		t.Errorf("actor_id = %v, se esperaba %d", storedActor, actorID)
	}
	if action != "user.create" || entityType != "user" || entityID != "7" {
		t.Errorf("campos de la fila inesperados: action=%q entity_type=%q entity_id=%q", action, entityType, entityID)
	}
}

func TestRecordLeavesSystemEventsWithoutActor(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	if err := w.Record(ctx, Entry{Action: "session.login_failed", EntityType: "user", Details: `{"username":"ana"}`}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	var actorID sql.NullInt64
	var beforeHash, afterHash sql.NullString
	err := db.QueryRowContext(ctx,
		"SELECT actor_id, before_hash, after_hash FROM audit_log ORDER BY id DESC LIMIT 1").
		Scan(&actorID, &beforeHash, &afterHash)
	if err != nil {
		t.Fatalf("no se pudo leer la fila: %v", err)
	}
	if actorID.Valid {
		t.Errorf("actor_id = %v, se esperaba nulo para un evento del sistema", actorID)
	}
	if beforeHash.Valid || afterHash.Valid {
		t.Errorf("se esperaban hashes nulos: before=%v after=%v", beforeHash, afterHash)
	}
}

// TestHashStateDetectsChange fija la semántica del hash de estado: estable ante
// el mismo contenido y distinto ante un cambio.
func TestHashStateDetectsChange(t *testing.T) {
	a := HashState(map[string]string{"full_name": "Ana", "role": "secretaria"})
	b := HashState(map[string]string{"full_name": "Ana", "role": "secretaria"})
	c := HashState(map[string]string{"full_name": "Ana", "role": "medico"})

	if a != b {
		t.Errorf("el mismo estado produjo hashes distintos: %q != %q", a, b)
	}
	if a == c {
		t.Errorf("estados distintos produjeron el mismo hash: %q", a)
	}
	if a == "" {
		t.Error("HashState devolvió cadena vacía")
	}
}

// TestUpdateAndDeleteAreRejected es la prueba negativa de inmutabilidad: la
// bitácora solo admite inserciones. Los disparadores no consultan la identidad,
// así que la restricción vale incluso para un superadministrador.
func TestUpdateAndDeleteAreRejected(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	if err := w.Record(ctx, Entry{Action: "user.create", EntityType: "user", EntityID: "1"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE audit_log SET action = 'alterado'"); err == nil {
		t.Error("la bitácora permitió un UPDATE")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM audit_log"); err == nil {
		t.Error("la bitácora permitió un DELETE")
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log").Scan(&count); err != nil {
		t.Fatalf("no se pudo contar la bitácora: %v", err)
	}
	if count != 1 {
		t.Errorf("filas en la bitácora = %d, se esperaba 1", count)
	}
}

// TestRecordChainsEntryHashes: cada evento se sella con su propia huella y enlaza
// con la del evento anterior; VerifyChain recorre la cadena intacta sin fallar.
func TestRecordChainsEntryHashes(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	entries := []Entry{
		{Action: "user.create", EntityType: "user", EntityID: "1"},
		{Action: "user.update", EntityType: "user", EntityID: "1"},
		{Action: "session.login", EntityType: "user", EntityID: "1"},
	}
	for _, e := range entries {
		if err := w.Record(ctx, e); err != nil {
			t.Fatalf("Record(%q) devolvió error: %v", e.Action, err)
		}
	}

	rows, err := db.QueryContext(ctx, "SELECT id, COALESCE(prev_hash, ''), COALESCE(entry_hash, '') FROM audit_log ORDER BY id ASC")
	if err != nil {
		t.Fatalf("no se pudo leer la bitácora: %v", err)
	}
	defer func() { _ = rows.Close() }()

	prev := ""
	count := 0
	for rows.Next() {
		var id int64
		var storedPrev, storedHash string
		if err := rows.Scan(&id, &storedPrev, &storedHash); err != nil {
			t.Fatalf("leer una fila de la bitácora: %v", err)
		}
		if storedHash == "" {
			t.Errorf("la fila %d no tiene huella encadenada", id)
		}
		if storedPrev != prev {
			t.Errorf("la fila %d enlaza con %q, se esperaba %q", id, storedPrev, prev)
		}
		prev = storedHash
		count++
	}
	if count != len(entries) {
		t.Fatalf("filas = %d, se esperaban %d", count, len(entries))
	}

	if err := NewReader(db).VerifyChain(ctx); err != nil {
		t.Errorf("VerifyChain falló sobre una cadena intacta: %v", err)
	}
}

// TestVerifyChainDetectsOutOfAppEdit: editar una fila por fuera de la aplicación
// (sorteando el disparador de inmutabilidad) cambia el contenido sin re-sellar la
// huella, y VerifyChain lo detecta.
func TestVerifyChainDetectsOutOfAppEdit(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	if err := w.Record(ctx, Entry{Action: "user.create", EntityType: "user"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}
	if err := w.Record(ctx, Entry{Action: "user.update", EntityType: "user"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	r := NewReader(db)
	if err := r.VerifyChain(ctx); err != nil {
		t.Fatalf("la cadena recién escrita no debería fallar: %v", err)
	}

	// Edición por fuera de la aplicación: se quita el disparador y se altera el
	// contenido de la primera fila sin re-sellar su huella.
	if _, err := db.ExecContext(ctx, "DROP TRIGGER audit_log_no_update"); err != nil {
		t.Fatalf("no se pudo quitar el disparador: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE audit_log SET action = 'alterado' WHERE id = 1"); err != nil {
		t.Fatalf("alterar la bitácora: %v", err)
	}

	if err := r.VerifyChain(ctx); !errors.Is(err, ErrChainBroken) {
		t.Errorf("err = %v, se esperaba ErrChainBroken", err)
	}
}

// TestVerifyChainAllowsEmptyLog: una bitácora sin filas no rompe la verificación.
func TestVerifyChainAllowsEmptyLog(t *testing.T) {
	db := newAuditDB(t)
	if err := NewReader(db).VerifyChain(context.Background()); err != nil {
		t.Errorf("VerifyChain sobre una bitácora vacía devolvió: %v", err)
	}
}

// TestConcurrentRecordsKeepTheChainLinear impide que dos escrituras simultáneas
// lean la misma huella anterior y bifurquen la cadena. Con una sola conexión,
// leer el último evento e insertar el siguiente no son atómicos por sí solos:
// entre las dos sentencias otra goroutine puede leer el mismo último evento.
// Una bifurcación no es una edición externa, pero VerifyChain no puede
// distinguirlas y denunciaría una manipulación inexistente.
func TestConcurrentRecordsKeepTheChainLinear(t *testing.T) {
	db := newAuditDB(t)
	w := NewWriter(db)
	ctx := context.Background()

	const writers, perWriter = 8, 4
	var wg sync.WaitGroup
	errs := make(chan error, writers*perWriter)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < perWriter; j++ {
				if err := w.Record(ctx, Entry{
					Action:     "test.concurrent",
					EntityType: "test",
					EntityID:   fmt.Sprintf("%d-%d", n, j),
				}); err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Record() en paralelo devolvió error: %v", err)
	}

	// Una cadena lineal usa cada huella anterior una sola vez. La primera fila
	// tiene la huella vacía, y solo ella.
	var forks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM (
		SELECT COALESCE(prev_hash, '') AS p FROM audit_log GROUP BY p HAVING COUNT(*) > 1
	)`).Scan(&forks); err != nil {
		t.Fatalf("no se pudo contar las bifurcaciones: %v", err)
	}
	if forks != 0 {
		t.Fatalf("la bitácora se bifurcó en %d puntos", forks)
	}
	if err := NewReader(db).VerifyChain(ctx); err != nil {
		t.Fatalf("VerifyChain() rechazó una bitácora escrita en paralelo: %v", err)
	}
}
