package migrations_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

func newMigratedDB(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return ctx, db
}

func TestBaseSchemaCreatesCoreTables(t *testing.T) {
	ctx, db := newMigratedDB(t)

	for _, table := range []string{"users", "roles", "audit_log", "schema_migrations"} {
		var name string
		err := db.QueryRowContext(ctx,
			"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&name)
		if err != nil {
			t.Errorf("no existe la tabla %q: %v", table, err)
		}
	}
}

// TestAuditLogIsAppendOnly es una prueba negativa: la bitácora de auditoría no
// debe poder modificarse ni borrarse, ni siquiera desde la propia aplicación.
func TestAuditLogIsAppendOnly(t *testing.T) {
	ctx, db := newMigratedDB(t)

	result, err := db.ExecContext(ctx,
		"INSERT INTO audit_log (occurred_at, action, entity_type, entity_id) VALUES (?, ?, ?, ?)",
		"2026-10-17T00:00:00Z", "usuario.lectura", "historia_clinica", "42")
	if err != nil {
		t.Fatalf("no se pudo insertar en la bitácora: %v", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id de la fila insertada: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE audit_log SET action = 'alterado' WHERE id = ?", id); err == nil {
		t.Error("la bitácora permitió un UPDATE")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM audit_log WHERE id = ?", id); err == nil {
		t.Error("la bitácora permitió un DELETE")
	}

	var action string
	if err := db.QueryRowContext(ctx, "SELECT action FROM audit_log WHERE id = ?", id).Scan(&action); err != nil {
		t.Fatalf("la fila de la bitácora desapareció: %v", err)
	}
	if action != "usuario.lectura" {
		t.Errorf("el contenido de la bitácora cambió: %q", action)
	}
}

// TestRolesAreData comprueba que un rol es una fila referenciada por el usuario
// y que la clave foránea está activa.
func TestRolesAreData(t *testing.T) {
	ctx, db := newMigratedDB(t)
	const now = "2026-10-17T00:00:00Z"

	roleResult, err := db.ExecContext(ctx,
		"INSERT INTO roles (name, description, is_system, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		"secretaria", "Rol de secretaría", 0, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar el rol: %v", err)
	}
	roleID, err := roleResult.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id del rol: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, role_id, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		"ana", "Ana Pérez", roleID, "hash", now, now); err != nil {
		t.Fatalf("no se pudo insertar el usuario: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, role_id, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		"beto", "Beto Ruiz", 9999, "hash", now, now); err == nil {
		t.Error("se aceptó un usuario con un rol inexistente: la clave foránea no está activa")
	}
}
