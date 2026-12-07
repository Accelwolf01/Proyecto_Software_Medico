package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
)

func newAdmin(t *testing.T, users *auth.UserService, username, password string) auth.User {
	t.Helper()
	user, err := users.Create(context.Background(), 0, auth.CreateUserInput{
		Username:     username,
		FullName:     "Dra. " + username,
		Password:     auth.PersonCredential(password),
		IsSuperadmin: true,
	})
	if err != nil {
		t.Fatalf("no se pudo crear el superadministrador %q: %v", username, err)
	}
	return user
}

func TestRecoverSuperadminChangesOnlyThatCredential(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	users, _ := newUsers(t, db)

	admin := newAdmin(t, users, "ana", "Clave-Vieja-1")
	// Un PIN viejo no debe sobrevivir: el rescate reemplaza la credencial de la
	// persona, no solo la contraseña.
	if _, err := db.Exec("UPDATE users SET pin_hash = 'pin-viejo' WHERE id = ?", admin.ID); err != nil {
		t.Fatalf("no se pudo sembrar el PIN: %v", err)
	}

	sessions := auth.NewSessionService(db, time.Hour)
	token, _, err := sessions.Create(ctx, admin.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("no se pudo crear la sesión: %v", err)
	}

	writer := audit.NewWriter(db)
	result, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Password: "Clave-Nueva-1",
		Host:     "consultorio-pc",
	})
	if err != nil {
		t.Fatalf("RecoverSuperadmin() devolvió error: %v", err)
	}
	if result.Username != "ana" || result.UserID != admin.ID {
		t.Errorf("el rescate apuntó a %q (%d), se esperaba ana (%d)", result.Username, result.UserID, admin.ID)
	}
	if result.SessionsClosed != 1 {
		t.Errorf("se cerraron %d sesiones, se esperaba 1", result.SessionsClosed)
	}

	// La contraseña vieja deja de servir y la nueva sirve.
	if _, err := users.Authenticate(ctx, "ana", auth.PersonCredential("Clave-Vieja-1")); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("la contraseña vieja sigue funcionando: %v", err)
	}
	recovered, err := users.Authenticate(ctx, "ana", auth.PersonCredential("Clave-Nueva-1"))
	if err != nil {
		t.Fatalf("la contraseña nueva no funciona: %v", err)
	}
	if !recovered.IsSuperadmin {
		t.Error("el rescate le quitó la condición de superadministrador")
	}

	// La sesión abierta no sobrevive al cambio de credencial.
	if _, err := sessions.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("la sesión anterior sigue viva: %v", err)
	}

	// El PIN se limpia.
	var pin sql.NullString
	if err := db.QueryRow("SELECT pin_hash FROM users WHERE id = ?", admin.ID).Scan(&pin); err != nil {
		t.Fatalf("no se pudo leer el PIN: %v", err)
	}
	if pin.Valid {
		t.Errorf("el PIN sobrevivió al rescate: %q", pin.String)
	}

	// La contraseña nueva no queda en claro en la base.
	var stored string
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id = ?", admin.ID).Scan(&stored); err != nil {
		t.Fatalf("no se pudo leer el hash: %v", err)
	}
	if strings.Contains(stored, "Clave-Nueva-1") || !strings.HasPrefix(stored, "$argon2id$") {
		t.Errorf("el hash almacenado no es correcto: %q", stored)
	}
}

func TestRecoveryLeavesAnIndelibleAuditRecord(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	users, _ := newUsers(t, db)
	newAdmin(t, users, "ana", "Clave-Vieja-1")

	writer := audit.NewWriter(db)
	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Password: "Clave-Nueva-1",
		Host:     "consultorio-pc",
	}); err != nil {
		t.Fatalf("RecoverSuperadmin() devolvió error: %v", err)
	}

	var (
		actor   *int64
		entity  string
		details string
	)
	err := db.QueryRow(
		`SELECT actor_id, entity_id, details FROM audit_log WHERE action = 'admin.recover'`).
		Scan(&actor, &entity, &details)
	if err != nil {
		t.Fatalf("no se encontró el registro del rescate: %v", err)
	}
	if actor != nil {
		t.Errorf("el rescate quedó atribuido al usuario %d; actor_id debe ser NULL", *actor)
	}
	if entity != "1" {
		t.Errorf("el rescate apunta a la entidad %q, se esperaba 1", entity)
	}
	for _, want := range []string{"physical_presence", "consultorio-pc", "sessions_closed"} {
		if !strings.Contains(details, want) {
			t.Errorf("el detalle del rescate no incluye %q: %s", want, details)
		}
	}
	if strings.Contains(details, "Clave-Nueva-1") {
		t.Errorf("el detalle del rescate contiene la contraseña en claro: %s", details)
	}

	// El registro es append-only: ni siquiera un administrador puede editarlo o
	// borrarlo, y la cadena de la bitácora sigue siendo verificable.
	if _, err := db.Exec("UPDATE audit_log SET action = 'otra' WHERE action = 'admin.recover'"); err == nil {
		t.Error("la base permitió editar el registro del rescate")
	}
	if _, err := db.Exec("DELETE FROM audit_log WHERE action = 'admin.recover'"); err == nil {
		t.Error("la base permitió borrar el registro del rescate")
	}
	if err := audit.NewReader(db).VerifyChain(ctx); err != nil {
		t.Errorf("la cadena de auditoría quedó rota: %v", err)
	}
}

func TestRecoveryRequiresANameWhenThereAreSeveralAdmins(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	users, _ := newUsers(t, db)
	newAdmin(t, users, "ana", "Clave-Ana-1")
	newAdmin(t, users, "beto", "Clave-Beto-1")

	writer := audit.NewWriter(db)
	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Password: "Clave-Nueva-1",
	}); !errors.Is(err, auth.ErrAmbiguousSuperadmin) {
		t.Fatalf("se esperaba ErrAmbiguousSuperadmin, se obtuvo: %v", err)
	}

	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Username: "beto",
		Password: "Clave-Nueva-1",
	}); err != nil {
		t.Fatalf("RecoverSuperadmin(beto) devolvió error: %v", err)
	}

	// Solo beto cambió: el rescate no toca a los demás administradores.
	if _, err := users.Authenticate(ctx, "beto", auth.PersonCredential("Clave-Nueva-1")); err != nil {
		t.Errorf("la contraseña nueva de beto no funciona: %v", err)
	}
	if _, err := users.Authenticate(ctx, "ana", auth.PersonCredential("Clave-Ana-1")); err != nil {
		t.Errorf("el rescate alteró la contraseña de ana: %v", err)
	}
}

func TestRecoveryRefusesAccountsWithoutThatPower(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	users, _ := newUsers(t, db)
	ana := newAdmin(t, users, "ana", "Clave-Ana-1")
	if _, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: "secre",
		FullName: "Secretaría",
		Password: auth.PersonCredential("Clave-Secre-1"),
	}); err != nil {
		t.Fatalf("no se pudo crear la secretaria: %v", err)
	}

	writer := audit.NewWriter(db)
	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Username: "secre",
		Password: "Clave-Nueva-1",
	}); !errors.Is(err, auth.ErrRecoveryTargetNotSuperadmin) {
		t.Fatalf("se esperaba ErrRecoveryTargetNotSuperadmin, se obtuvo: %v", err)
	}
	if _, err := users.Authenticate(ctx, "secre", auth.PersonCredential("Clave-Secre-1")); err != nil {
		t.Errorf("la contraseña de la secretaria cambió sin permiso: %v", err)
	}

	// Una cuenta desactivada no se puede rescatar y, si era la única, no hay
	// superadministrador activo. Se desactiva por SQL directo porque el servicio
	// impide dejar el sistema sin administrador (T1.16); acá simulamos una base
	// que ya quedó en ese estado.
	if _, err := db.Exec("UPDATE users SET disabled_at = ? WHERE id = ?",
		time.Now().UTC().Format(time.RFC3339Nano), ana.ID); err != nil {
		t.Fatalf("no se pudo desactivar al administrador: %v", err)
	}
	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Password: "Clave-Nueva-1",
	}); !errors.Is(err, auth.ErrNoActiveSuperadmin) {
		t.Fatalf("se esperaba ErrNoActiveSuperadmin, se obtuvo: %v", err)
	}
}

func TestRecoveryRejectsAShortPassword(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	users, _ := newUsers(t, db)
	newAdmin(t, users, "ana", "Clave-Ana-1")

	writer := audit.NewWriter(db)
	if _, err := auth.RecoverSuperadmin(ctx, db, writer, auth.RecoveryInput{
		Password: "corta",
	}); !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("se esperaba ErrInvalidInput, se obtuvo: %v", err)
	}
	if _, err := users.Authenticate(ctx, "ana", auth.PersonCredential("Clave-Ana-1")); err != nil {
		t.Errorf("la contraseña original se perdió: %v", err)
	}
}
