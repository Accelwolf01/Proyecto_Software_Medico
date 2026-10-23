package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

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
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	return db
}

var userSeq int64

func uniqueName() string {
	return "user-" + strconv.FormatInt(atomic.AddInt64(&userSeq, 1), 10)
}

func newUsers(t *testing.T, db *sql.DB) (*auth.UserService, *recordingAuditor) {
	t.Helper()
	rec := &recordingAuditor{}
	return auth.NewUserService(db, rec), rec
}

// --- Contraseñas ---

func TestPasswordHashIsVerifiableAndSalted(t *testing.T) {
	first, err := auth.HashPassword("Contraseña-Segura-1")
	if err != nil {
		t.Fatalf("HashPassword() devolvió error: %v", err)
	}
	second, err := auth.HashPassword("Contraseña-Segura-1")
	if err != nil {
		t.Fatalf("HashPassword() devolvió error: %v", err)
	}

	if first == second {
		t.Error("dos hashes de la misma contraseña coinciden: falta sal")
	}
	if !strings.HasPrefix(first, "$argon2id$") {
		t.Errorf("el hash no está en formato argon2id: %q", first)
	}
	if strings.Contains(first, "Contraseña-Segura-1") {
		t.Error("el hash contiene la contraseña en claro")
	}

	ok, err := auth.VerifyPassword("Contraseña-Segura-1", first)
	if err != nil {
		t.Fatalf("VerifyPassword() devolvió error: %v", err)
	}
	if !ok {
		t.Error("VerifyPassword() rechazó la contraseña correcta")
	}

	if ok, err := auth.VerifyPassword("otra-contraseña", first); err != nil {
		t.Fatalf("VerifyPassword() devolvió error: %v", err)
	} else if ok {
		t.Error("VerifyPassword() aceptó una contraseña incorrecta")
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	if _, err := auth.VerifyPassword("x", "no-es-un-hash"); err == nil {
		t.Error("VerifyPassword() aceptó un hash malformado")
	}
}

// --- Usuarios ---

func TestCreateUserStoresHashNotPlaintext(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	const password = "Clave-Muy-Secreta-9"
	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana Pérez", Password: password})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}

	var stored string
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id = ?", user.ID).Scan(&stored); err != nil {
		t.Fatalf("no se pudo leer el hash: %v", err)
	}
	if stored == password {
		t.Fatal("la contraseña se guardó en claro")
	}
	if !strings.HasPrefix(stored, "$argon2id$") {
		t.Errorf("el hash almacenado no es argon2id: %q", stored)
	}
}

func TestCreateUserRejectsShortPassword(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)

	if _, err := users.Create(context.Background(), 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "corta"}); err == nil {
		t.Error("Create() aceptó una contraseña demasiado corta")
	}
}

func TestCreateUserRejectsDuplicateUsernameRegardlessOfCase(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()
	name := uniqueName()

	if _, err := users.Create(ctx, 0, auth.CreateUserInput{Username: name, FullName: "Ana", Password: "Clave-Segura-1"}); err != nil {
		t.Fatalf("primer Create() devolvió error: %v", err)
	}
	_, err := users.Create(ctx, 0, auth.CreateUserInput{Username: strings.ToUpper(name), FullName: "Beto", Password: "Clave-Segura-2"})
	if !errors.Is(err, auth.ErrUsernameTaken) {
		t.Errorf("segundo Create() error = %v, se esperaba ErrUsernameTaken", err)
	}
}

func TestAuthenticateAcceptsCorrectPassword(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()
	name := uniqueName()

	if _, err := users.Create(ctx, 0, auth.CreateUserInput{Username: name, FullName: "Ana", Password: "Clave-Segura-1"}); err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if _, err := users.Authenticate(ctx, strings.ToUpper(name), "Clave-Segura-1"); err != nil {
		t.Errorf("Authenticate() rechazó credenciales válidas: %v", err)
	}
}

func TestAuthenticateRejectsWrongPasswordAndUnknownUser(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()
	name := uniqueName()

	if _, err := users.Create(ctx, 0, auth.CreateUserInput{Username: name, FullName: "Ana", Password: "Clave-Segura-1"}); err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}

	if _, err := users.Authenticate(ctx, name, "incorrecta"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("contraseña incorrecta: error = %v, se esperaba ErrInvalidCredentials", err)
	}
	if _, err := users.Authenticate(ctx, "no-existe", "Clave-Segura-1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("usuario inexistente: error = %v, se esperaba ErrInvalidCredentials (uniforme)", err)
	}
}

func TestAuthenticateRejectsDisabledUser(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()
	name := uniqueName()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: name, FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if err := users.Disable(ctx, 0, user.ID); err != nil {
		t.Fatalf("Disable() devolvió error: %v", err)
	}
	if _, err := users.Authenticate(ctx, name, "Clave-Segura-1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("usuario desactivado: error = %v, se esperaba ErrInvalidCredentials", err)
	}
}

// --- Protección del último superadministrador ---

// TestDisableLastSuperadminFails es la prueba negativa obligatoria: el último
// superadministrador activo no puede desactivarse.
func TestDisableLastSuperadminFails(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	admin, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Admin", Password: "Clave-Segura-1", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}

	if err := users.Disable(ctx, admin.ID, admin.ID); !errors.Is(err, auth.ErrLastSuperadmin) {
		t.Fatalf("Disable() error = %v, se esperaba ErrLastSuperadmin", err)
	}

	reloaded, err := users.ByID(ctx, admin.ID)
	if err != nil {
		t.Fatalf("ByID() devolvió error: %v", err)
	}
	if reloaded.Disabled() {
		t.Error("el último superadministrador quedó desactivado de todos modos")
	}
}

func TestDisableSuperadminAllowedWhenAnotherIsActive(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	first, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Admin 1", Password: "Clave-Segura-1", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("Create() del primero devolvió error: %v", err)
	}
	second, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Admin 2", Password: "Clave-Segura-2", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("Create() del segundo devolvió error: %v", err)
	}

	if err := users.Disable(ctx, second.ID, first.ID); err != nil {
		t.Fatalf("Disable() devolvió error con otro superadministrador activo: %v", err)
	}
}

func TestDisableOrdinaryUserSucceeds(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Secretaria", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if err := users.Disable(ctx, 0, user.ID); err != nil {
		t.Fatalf("Disable() devolvió error: %v", err)
	}
	reloaded, _ := users.ByID(ctx, user.ID)
	if !reloaded.Disabled() {
		t.Error("el usuario no quedó desactivado")
	}
}

// --- Auditoría de las acciones del administrador ---

func TestUserMutationsAreAudited(t *testing.T) {
	db := newDB(t)
	users, rec := newUsers(t, db)

	admin, err := users.Create(context.Background(), 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Admin", Password: "Clave-Segura-1", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if admin.ID == 0 {
		t.Fatal("el usuario creado no tiene identificador")
	}
	if len(rec.entries) != 1 || rec.entries[0].Action != "user.create" {
		t.Fatalf("la creación no quedó auditada: %+v", rec.entries)
	}
	if rec.entries[0].AfterHash == "" {
		t.Error("la auditoría no registró el hash del estado posterior")
	}
}

// TestAuditNeverContainsThePassword comprueba que la contraseña no aparezca en
// ningún campo del evento de auditoría.
func TestAuditNeverContainsThePassword(t *testing.T) {
	db := newDB(t)
	users, rec := newUsers(t, db)

	const password = "Clave-Unica-Irrepetible-77"
	if _, err := users.Create(context.Background(), 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: password}); err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}

	for _, e := range rec.entries {
		joined := e.Action + e.EntityType + e.EntityID + e.BeforeHash + e.AfterHash + e.Details
		if strings.Contains(joined, password) {
			t.Fatalf("la auditoría contiene la contraseña: %+v", e)
		}
	}
}

// --- Sesiones ---

func TestSessionExpires(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}

	base := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	sessions.SetClock(func() time.Time { return base })
	token, _, err := sessions.Create(ctx, user.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create() de la sesión devolvió error: %v", err)
	}

	// Dentro de la vigencia la sesión es válida.
	if _, err := sessions.Lookup(ctx, token); err != nil {
		t.Fatalf("la sesión recién creada no es válida: %v", err)
	}

	// Pasado el tiempo de vida, deja de ser válida.
	sessions.SetClock(func() time.Time { return base.Add(2 * time.Hour) })
	if _, err := sessions.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("sesión vencida: error = %v, se esperaba ErrSessionInvalid", err)
	}
}

func TestClosedSessionIsInvalid(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	token, _, err := sessions.Create(ctx, user.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create() de la sesión devolvió error: %v", err)
	}
	if err := sessions.Close(ctx, token); err != nil {
		t.Fatalf("Close() devolvió error: %v", err)
	}
	if _, err := sessions.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("sesión cerrada: error = %v, se esperaba ErrSessionInvalid", err)
	}
}

func TestLookupRejectsUnknownToken(t *testing.T) {
	db := newDB(t)
	sessions := auth.NewSessionService(db, time.Hour)

	if _, err := sessions.Lookup(context.Background(), "testigo-inventado"); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("testigo desconocido: error = %v, se esperaba ErrSessionInvalid", err)
	}
}

// TestSetPasswordReplacesCredentialAndClosesSessions: restablecer una contraseña
// deja de valer la anterior y cierra las sesiones abiertas de esa cuenta.
func TestSetPasswordReplacesCredentialAndClosesSessions(t *testing.T) {
	db := newDB(t)
	users, rec := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	admin, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Admin", Password: "Clave-Admin-1", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("crear el administrador: %v", err)
	}
	victim, err := users.Create(ctx, admin.ID, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Profesional", Password: "Clave-Vieja-1"})
	if err != nil {
		t.Fatalf("crear la cuenta: %v", err)
	}
	token, _, err := sessions.Create(ctx, victim.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("abrir la sesión: %v", err)
	}

	if err := users.SetPassword(ctx, admin.ID, victim.ID, "Clave-Nueva-2"); err != nil {
		t.Fatalf("SetPassword() devolvió error: %v", err)
	}
	if _, err := users.Authenticate(ctx, victim.Username, "Clave-Vieja-1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("la contraseña anterior sigue valiendo: error = %v", err)
	}
	if _, err := users.Authenticate(ctx, victim.Username, "Clave-Nueva-2"); err != nil {
		t.Errorf("la contraseña nueva no funciona: %v", err)
	}
	if _, err := sessions.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("la sesión anterior sigue viva: error = %v", err)
	}

	auditada := false
	for _, entry := range rec.entries {
		if entry.Action == "user.password" && entry.EntityID == strconv.FormatInt(victim.ID, 10) {
			auditada = true
		}
	}
	if !auditada {
		t.Errorf("el restablecimiento no quedó auditado: %+v", rec.entries)
	}
}

// TestSetPasswordRejectsShortPassword: la política de longitud es la misma que
// en el alta de cuentas.
func TestSetPasswordRejectsShortPassword(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	admin, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Admin", Password: "Clave-Admin-1", IsSuperadmin: true})
	if err != nil {
		t.Fatalf("crear el administrador: %v", err)
	}
	if err := users.SetPassword(ctx, admin.ID, admin.ID, "corta"); !errors.Is(err, auth.ErrInvalidInput) {
		t.Errorf("contraseña corta: error = %v, se esperaba ErrInvalidInput", err)
	}
}

// TestChangePasswordSelfService: el usuario puede cambiar su propia contraseña
// verificando la actual. La sesión se cierra y la nueva funciona.
func TestChangePasswordSelfService(t *testing.T) {
	db := newDB(t)
	users, rec := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Usuario", Password: "Clave-Actual-1"})
	if err != nil {
		t.Fatalf("crear usuario: %v", err)
	}
	// Abrir una sesión
	token, _, err := sessions.Create(ctx, user.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("crear sesión: %v", err)
	}

	// Cambiar la contraseña (usuario conoce la actual)
	if err := users.ChangePassword(ctx, user.ID, "Clave-Actual-1", "Clave-Nueva-2"); err != nil {
		t.Fatalf("ChangePassword() devolvió error: %v", err)
	}

	// La antigua ya no funciona
	if _, err := users.Authenticate(ctx, user.Username, "Clave-Actual-1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("la contraseña anterior sigue valiendo: error = %v", err)
	}
	// La nueva sí funciona
	if _, err := users.Authenticate(ctx, user.Username, "Clave-Nueva-2"); err != nil {
		t.Errorf("la contraseña nueva no funciona: %v", err)
	}
	// La sesión se cerró
	if _, err := sessions.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("la sesión anterior sigue viva: error = %v", err)
	}

	// Auditado
	auditada := false
	for _, entry := range rec.entries {
		if entry.Action == "user.password" && entry.EntityID == strconv.FormatInt(user.ID, 10) {
			auditada = true
		}
	}
	if !auditada {
		t.Errorf("el cambio no quedó auditado: %+v", rec.entries)
	}
}

// TestChangePasswordRejectsWrongOld: contraseña actual incorrecta falla.
func TestChangePasswordRejectsWrongOld(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Usuario", Password: "Clave-Actual-1"})
	if err != nil {
		t.Fatalf("crear usuario: %v", err)
	}
	if err := users.ChangePassword(ctx, user.ID, "Mala-Clave-0", "Clave-Nueva-2"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("contraseña actual incorrecta: error = %v, se esperaba ErrInvalidCredentials", err)
	}
}

// TestChangePasswordRejectsShortNew: la nueva debe cumplir longitud mínima.
func TestChangePasswordRejectsShortNew(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{
		Username: uniqueName(), FullName: "Usuario", Password: "Clave-Actual-1"})
	if err != nil {
		t.Fatalf("crear usuario: %v", err)
	}
	if err := users.ChangePassword(ctx, user.ID, "Clave-Actual-1", "corta"); !errors.Is(err, auth.ErrInvalidInput) {
		t.Errorf("contraseña nueva corta: error = %v, se esperaba ErrInvalidInput", err)
	}
}
