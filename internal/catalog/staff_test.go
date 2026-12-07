package catalog_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
)

func seedStaffUser(t *testing.T, ctx context.Context, db *sql.DB, username string) int64 {
	t.Helper()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, 'hash', ?, ?)",
		username, "Cuenta "+username, stamp, stamp)
	if err != nil {
		t.Fatalf("sembrar la cuenta %q: %v", username, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id de la cuenta: %v", err)
	}
	return id
}

// TestSetUserSpecialtiesReplacesTheWholeSet: la asignación entra entera. Un
// profesional puede ejercer varias especialidades y quitarlas después.
func TestSetUserSpecialtiesReplacesTheWholeSet(t *testing.T) {
	ctx, db, svc := newService(t)
	userID := seedStaffUser(t, ctx, db, "doctor")

	if _, err := svc.SetEnabled(ctx, 0, "dentistry", true); err != nil {
		t.Fatalf("activar odontología: %v", err)
	}

	assigned, err := svc.SetUserSpecialties(ctx, 1, userID, []string{"medicine", "dentistry"})
	if err != nil {
		t.Fatalf("asignar especialidades: %v", err)
	}
	if len(assigned) != 2 || assigned[0] != "dentistry" || assigned[1] != "medicine" {
		t.Fatalf("asignadas = %v, se esperaban dentistry y medicine en orden", assigned)
	}

	// Reemplazar por una sola deja la cuenta ejerciendo solo esa.
	assigned, err = svc.SetUserSpecialties(ctx, 1, userID, []string{"medicine"})
	if err != nil {
		t.Fatalf("reemplazar especialidades: %v", err)
	}
	if len(assigned) != 1 || assigned[0] != "medicine" {
		t.Fatalf("asignadas = %v, se esperaba solo medicine", assigned)
	}

	// Quitar todo deja la cuenta sin especialidades: no es profesional.
	assigned, err = svc.SetUserSpecialties(ctx, 1, userID, nil)
	if err != nil {
		t.Fatalf("quitar especialidades: %v", err)
	}
	if len(assigned) != 0 {
		t.Fatalf("asignadas = %v, se esperaba una lista vacía", assigned)
	}
}

// TestSetUserSpecialtiesRejectsUnknownCode: un código inexistente corta la
// asignación entera; no queda una relación a medio guardar.
func TestSetUserSpecialtiesRejectsUnknownCode(t *testing.T) {
	ctx, db, svc := newService(t)
	userID := seedStaffUser(t, ctx, db, "doctor")

	_, err := svc.SetUserSpecialties(ctx, 1, userID, []string{"medicine", "inventada"})
	if !errors.Is(err, catalog.ErrSpecialtyNotFound) {
		t.Fatalf("error = %v, se esperaba ErrSpecialtyNotFound", err)
	}
	assigned, err := svc.SpecialtiesForUser(ctx, userID)
	if err != nil {
		t.Fatalf("leer asignadas: %v", err)
	}
	if len(assigned) != 0 {
		t.Fatalf("asignadas = %v, no debía quedar nada guardado", assigned)
	}
}

// TestSpecialtiesByUserGroupsAssignments: la pantalla de usuarios resuelve todas
// las asignaciones en una sola lectura.
func TestSpecialtiesByUserGroupsAssignments(t *testing.T) {
	ctx, db, svc := newService(t)
	uno := seedStaffUser(t, ctx, db, "uno")
	dos := seedStaffUser(t, ctx, db, "dos")

	if _, err := svc.SetUserSpecialties(ctx, 1, uno, []string{"medicine"}); err != nil {
		t.Fatalf("asignar a uno: %v", err)
	}
	if _, err := svc.SetUserSpecialties(ctx, 1, dos, []string{"dentistry"}); err != nil {
		t.Fatalf("asignar a dos: %v", err)
	}

	grupos, err := svc.SpecialtiesByUser(ctx)
	if err != nil {
		t.Fatalf("agrupar asignaciones: %v", err)
	}
	if len(grupos[uno]) != 1 || grupos[uno][0] != "medicine" {
		t.Errorf("uno = %v, se esperaba [medicine]", grupos[uno])
	}
	if len(grupos[dos]) != 1 || grupos[dos][0] != "dentistry" {
		t.Errorf("dos = %v, se esperaba [dentistry]", grupos[dos])
	}
}
