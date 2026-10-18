package permissions_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// recordingAuditor captura los eventos de auditoría para comprobar que los
// cambios de permisos queden registrados.
type recordingAuditor struct{ entries []audit.Entry }

func (r *recordingAuditor) Record(_ context.Context, e audit.Entry) error {
	r.entries = append(r.entries, e)
	return nil
}

func (r *recordingAuditor) RecordTx(_ context.Context, _ *sql.Tx, e audit.Entry) error {
	r.entries = append(r.entries, e)
	return nil
}

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "perm.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return db
}

func testRegistry() *permissions.Registry {
	r := permissions.NewRegistry()
	err := r.Register(
		permissions.Definition{Key: "users.read", Module: "users", Description: "Ver usuarios"},
		permissions.Definition{Key: "users.create", Module: "users", Description: "Crear usuarios"},
		permissions.Definition{Key: "audit.read", Module: "audit", Description: "Consultar la auditoría"},
	)
	if err != nil {
		panic(err)
	}
	return r
}

const now = "2026-10-17T12:00:00Z"

var userSeq int64

func insertUser(t *testing.T, db *sql.DB, roleID int64, superadmin bool) int64 {
	t.Helper()
	flag := 0
	if superadmin {
		flag = 1
	}
	var role any
	if roleID != 0 {
		role = roleID
	}
	username := fmt.Sprintf("user-%d", atomic.AddInt64(&userSeq, 1))
	res, err := db.Exec(
		"INSERT INTO users (username, full_name, role_id, is_superadmin, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		username, "Usuario", role, flag, "hash", now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar el usuario: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func insertRole(t *testing.T, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.Exec(
		"INSERT INTO roles (name, description, created_at, updated_at) VALUES (?, ?, ?, ?)",
		name, "Rol de prueba", now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar el rol: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func grantRole(t *testing.T, db *sql.DB, roleID int64, permission string) {
	t.Helper()
	if _, err := db.Exec(
		"INSERT INTO role_permissions (role_id, permission, created_at) VALUES (?, ?, ?)",
		roleID, permission, now); err != nil {
		t.Fatalf("no se pudo conceder %q al rol: %v", permission, err)
	}
}

func newService(t *testing.T, db *sql.DB) (*permissions.Service, *recordingAuditor) {
	t.Helper()
	rec := &recordingAuditor{}
	return permissions.NewService(db, testRegistry(), rec), rec
}

// TestEffectiveUnionsRoleAndAllowOverride: el permiso efectivo es la unión del
// rol con las excepciones concedidas.
func TestEffectiveUnionsRoleAndAllowOverride(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	roleID := insertRole(t, db, "secretaria")
	grantRole(t, db, roleID, "users.read")
	userID := insertUser(t, db, roleID, false)

	if err := svc.SetOverride(context.Background(), userID, userID, "users.create", permissions.EffectAllow, "cubrir vacaciones"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}

	effective, err := svc.Effective(context.Background(), permissions.Principal{UserID: userID, RoleID: roleID})
	if err != nil {
		t.Fatalf("Effective() devolvió error: %v", err)
	}
	if !effective["users.read"] {
		t.Error("falta el permiso del rol users.read")
	}
	if !effective["users.create"] {
		t.Error("falta la excepción concedida users.create")
	}
}

// TestEffectiveDenyWinsOverRoleGrant es la prueba negativa central del modelo:
// una excepción denegada gana sobre una concesión del rol.
func TestEffectiveDenyWinsOverRoleGrant(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	roleID := insertRole(t, db, "medico")
	grantRole(t, db, roleID, "users.read")
	userID := insertUser(t, db, roleID, false)

	if err := svc.SetOverride(context.Background(), userID, userID, "users.read", permissions.EffectDeny, "conflicto de interés"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}

	has, err := svc.Has(context.Background(), permissions.Principal{UserID: userID, RoleID: roleID}, "users.read")
	if err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	}
	if has {
		t.Error("la denegación explícita no ganó sobre la concesión del rol")
	}
}

// TestEffectiveDenyWinsOverAllowOverride: si coexisten una concesión y una
// denegación para el mismo permiso, la denegación gana.
func TestEffectiveDenyWinsOverAllowOverride(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	userID := insertUser(t, db, 0, false)
	ctx := context.Background()

	if err := svc.SetOverride(ctx, userID, userID, "users.read", permissions.EffectAllow, "primer intento"); err != nil {
		t.Fatalf("SetOverride(allow) devolvió error: %v", err)
	}
	if err := svc.SetOverride(ctx, userID, userID, "users.read", permissions.EffectDeny, "se revierte"); err != nil {
		t.Fatalf("SetOverride(deny) devolvió error: %v", err)
	}

	if has, err := svc.Has(ctx, permissions.Principal{UserID: userID}, "users.read"); err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	} else if has {
		t.Error("la denegación no ganó sobre la concesión individual")
	}
}

// TestHasDefaultsToDeny: por defecto se deniega todo permiso no otorgado.
func TestHasDefaultsToDeny(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	userID := insertUser(t, db, 0, false)

	has, err := svc.Has(context.Background(), permissions.Principal{UserID: userID}, "users.create")
	if err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	}
	if has {
		t.Error("se concedió un permiso que nadie otorgó: debería denegarse por defecto")
	}
}

// TestSuperadminHasEveryRegisteredPermission: la bandera de superadministrador
// posee implícitamente todos los permisos registrados.
func TestSuperadminHasEveryRegisteredPermission(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	userID := insertUser(t, db, 0, true)

	has, err := svc.Has(context.Background(), permissions.Principal{UserID: userID, IsSuperadmin: true}, "audit.read")
	if err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	}
	if !has {
		t.Error("el superadministrador no posee un permiso registrado")
	}
}

// TestSuperadminIncludesPermissionsAddedLater: un permiso declarado después
// también queda cubierto por la bandera.
func TestSuperadminIncludesPermissionsAddedLater(t *testing.T) {
	db := newDB(t)
	registry := permissions.NewRegistry()
	if err := registry.Register(permissions.Definition{Key: "users.read", Module: "users"}); err != nil {
		t.Fatalf("Register() devolvió error: %v", err)
	}
	svc := permissions.NewService(db, registry, &recordingAuditor{})

	// Un módulo que aparece después declara un permiso nuevo.
	if err := registry.Register(permissions.Definition{Key: "patients.export", Module: "patients"}); err != nil {
		t.Fatalf("Register() del permiso nuevo devolvió error: %v", err)
	}

	if has, err := svc.Has(context.Background(), permissions.Principal{IsSuperadmin: true}, "patients.export"); err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	} else if !has {
		t.Error("el superadministrador no cubrió un permiso declarado después")
	}
}

// TestSetOverrideRejectsUnknownPermission: no se puede guardar una excepción
// para un permiso que ningún módulo declaró.
func TestSetOverrideRejectsUnknownPermission(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	userID := insertUser(t, db, 0, false)

	err := svc.SetOverride(context.Background(), userID, userID, "inexistente.permiso", permissions.EffectAllow, "")
	if err == nil {
		t.Fatal("SetOverride() aceptó un permiso desconocido")
	}
}

// TestSetOverrideIsAudited: cada concesión o revocación queda registrada con su
// actor y su efecto.
func TestSetOverrideIsAudited(t *testing.T) {
	db := newDB(t)
	svc, rec := newService(t, db)
	actor := insertUser(t, db, 0, true)
	target := insertUser(t, db, 0, false)
	ctx := context.Background()

	if err := svc.SetOverride(ctx, actor, target, "users.read", permissions.EffectDeny, "sin acceso"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}
	if len(rec.entries) != 1 {
		t.Fatalf("eventos de auditoría = %d, se esperaba 1", len(rec.entries))
	}
	if rec.entries[0].ActorID != actor {
		t.Errorf("actor auditado = %d, se esperaba %d", rec.entries[0].ActorID, actor)
	}
	if rec.entries[0].Action != "permission.deny" {
		t.Errorf("acción auditada = %q, se esperaba %q", rec.entries[0].Action, "permission.deny")
	}
}

// TestRevokeOverrideRestoresRolePermission: al revocar una excepción, vuelve a
// regir lo que concede el rol.
func TestRevokeOverrideRestoresRolePermission(t *testing.T) {
	db := newDB(t)
	svc, _ := newService(t, db)
	roleID := insertRole(t, db, "enfermeria")
	grantRole(t, db, roleID, "users.read")
	userID := insertUser(t, db, roleID, false)
	ctx := context.Background()

	if err := svc.SetOverride(ctx, userID, userID, "users.read", permissions.EffectDeny, "temporal"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}
	p := permissions.Principal{UserID: userID, RoleID: roleID}
	if has, _ := svc.Has(ctx, p, "users.read"); has {
		t.Fatal("la denegación no estaba vigente antes de revocar")
	}
	if err := svc.RevokeOverride(ctx, userID, userID, "users.read"); err != nil {
		t.Fatalf("RevokeOverride() devolvió error: %v", err)
	}
	if has, err := svc.Has(ctx, p, "users.read"); err != nil {
		t.Fatalf("Has() devolvió error: %v", err)
	} else if !has {
		t.Error("tras revocar la excepción no volvió la concesión del rol")
	}
}
