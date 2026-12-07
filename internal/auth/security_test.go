package auth_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
)

// --- Separación de tipos de credencial (T1.19) ---

// Las firmas son parte del contrato: si alguien vuelve a aceptar un string
// suelto, esta asignación deja de compilar.
var (
	_ func(auth.PersonCredential) (string, error)                                                = auth.HashPassword
	_ func(auth.PersonCredential, string) (bool, error)                                          = auth.VerifyPassword
	_ func(*auth.UserService, context.Context, string, auth.PersonCredential) (auth.User, error) = (*auth.UserService).Authenticate
)

// TestNoAuthEntryPointAcceptsAMachineKey recorre los métodos públicos de los
// servicios de identidad y falla si alguno declara un parámetro MachineKey. La
// clave de servidor sirve para rutas de máquina; nunca debe poder entrar al
// camino de identidad de una persona.
func TestNoAuthEntryPointAcceptsAMachineKey(t *testing.T) {
	machineType := reflect.TypeOf((*auth.MachineKey)(nil)).Elem()
	personType := reflect.TypeOf((*auth.PersonCredential)(nil)).Elem()
	if machineType == personType {
		t.Fatal("MachineKey y PersonCredential son el mismo tipo")
	}

	services := []reflect.Type{
		reflect.TypeOf(&auth.UserService{}),
		reflect.TypeOf(&auth.SessionService{}),
	}
	sawPerson := false
	for _, service := range services {
		for i := 0; i < service.NumMethod(); i++ {
			method := service.Method(i)
			params := method.Type
			for j := 1; j < params.NumIn(); j++ { // el índice 0 es el receptor
				if params.In(j) == machineType {
					t.Errorf("%s.%s acepta una clave de máquina en un camino de identidad", service.Elem().Name(), method.Name)
				}
				if params.In(j) == personType {
					sawPerson = true
				}
			}
		}
	}
	if !sawPerson {
		t.Error("ningún servicio declara una credencial de persona: la separación no está tipada")
	}
}

// TestMachineKeyNeverAuthenticates comprueba el invariante en tiempo de
// ejecución: una clave de servidor, incluso convertida a la fuerza, no abre
// sesión ni autentica.
func TestMachineKeyNeverAuthenticates(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	key := auth.MachineKey("clave-de-servidor-para-pruebas")
	if _, err := users.Authenticate(ctx, uniqueName(), auth.PersonCredential(key)); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("Authenticate() con una clave de máquina: error = %v, se esperaba ErrInvalidCredentials", err)
	}
	if _, err := sessions.Lookup(ctx, string(key)); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("Lookup() con una clave de máquina: error = %v, se esperaba ErrSessionInvalid", err)
	}
}

// --- PIN y cambio rápido de usuario (T1.20) ---

func TestSetPINStoresHashNotPlaintext(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if err := users.SetPIN(ctx, user.ID, user.ID, "4821"); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	var stored string
	if err := db.QueryRow("SELECT pin_hash FROM users WHERE id = ?", user.ID).Scan(&stored); err != nil {
		t.Fatalf("no se pudo leer el PIN: %v", err)
	}
	if stored == "4821" {
		t.Fatal("el PIN se guardó en claro")
	}
	if !strings.HasPrefix(stored, "$argon2id$") {
		t.Errorf("el PIN almacenado no es argon2id: %q", stored)
	}
}

func TestSetPINRejectsShortOrNonNumericPIN(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	for _, pin := range []auth.PersonCredential{"123", "123456789", "12a4"} {
		if err := users.SetPIN(ctx, user.ID, user.ID, pin); !errors.Is(err, auth.ErrInvalidInput) {
			t.Errorf("SetPIN(%q) error = %v, se esperaba ErrInvalidInput", pin, err)
		}
	}
}

func TestVerifyPINSeparatesRightFromWrong(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if err := users.SetPIN(ctx, user.ID, user.ID, "4821"); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	if ok, err := users.VerifyPIN(ctx, user.ID, "4821"); err != nil || !ok {
		t.Errorf("VerifyPIN() rechazó el PIN correcto: ok=%v err=%v", ok, err)
	}
	if ok, err := users.VerifyPIN(ctx, user.ID, "0000"); err != nil || ok {
		t.Errorf("VerifyPIN() aceptó un PIN incorrecto: ok=%v err=%v", ok, err)
	}
}

func TestVerifyPINRejectsUserWithoutPIN(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if ok, err := users.VerifyPIN(ctx, user.ID, "4821"); err != nil || ok {
		t.Errorf("VerifyPIN() sin PIN configurado: ok=%v err=%v, se esperaba falso sin error", ok, err)
	}
}

func TestSetPINIsAuditedWithoutThePIN(t *testing.T) {
	db := newDB(t)
	users, rec := newUsers(t, db)
	ctx := context.Background()

	user, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	rec.entries = nil
	const pin = "4821"
	if err := users.SetPIN(ctx, user.ID, user.ID, pin); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	if len(rec.entries) != 1 || rec.entries[0].Action != "user.pin_set" {
		t.Fatalf("el cambio de PIN no quedó auditado: %+v", rec.entries)
	}
	entry := rec.entries[0]
	joined := entry.Action + entry.EntityType + entry.EntityID + entry.BeforeHash + entry.AfterHash + entry.Details
	if strings.Contains(joined, pin) {
		t.Fatalf("la auditoría contiene el PIN: %+v", entry)
	}
}

func TestUsersWithPINListsOnlyConfiguredAccounts(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	ctx := context.Background()

	withPIN, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() devolvió error: %v", err)
	}
	if _, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Beto", Password: "Clave-Segura-2"}); err != nil {
		t.Fatalf("Create() del segundo devolvió error: %v", err)
	}
	if err := users.SetPIN(ctx, withPIN.ID, withPIN.ID, "4821"); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	list, err := users.UsersWithPIN(ctx)
	if err != nil {
		t.Fatalf("UsersWithPIN() devolvió error: %v", err)
	}
	if len(list) != 1 || list[0].ID != withPIN.ID {
		t.Errorf("UsersWithPIN() = %+v, se esperaba solo al usuario %d", list, withPIN.ID)
	}
}

func TestLockAndUnlockSession(t *testing.T) {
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

	if err := sessions.Lock(ctx, token); err != nil {
		t.Fatalf("Lock() devolvió error: %v", err)
	}
	locked, err := sessions.Lookup(ctx, token)
	if err != nil {
		t.Fatalf("la sesión bloqueada debe seguir siendo válida: %v", err)
	}
	if !locked.Locked() {
		t.Error("la sesión no quedó bloqueada")
	}

	if err := sessions.Unlock(ctx, token); err != nil {
		t.Fatalf("Unlock() devolvió error: %v", err)
	}
	unlocked, err := sessions.Lookup(ctx, token)
	if err != nil {
		t.Fatalf("Lookup() tras desbloquear devolvió error: %v", err)
	}
	if unlocked.Locked() {
		t.Error("la sesión no se desbloqueó")
	}
}

func TestSwitchClosesOldSessionAndOpensNewOne(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	first, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() del primero devolvió error: %v", err)
	}
	second, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Beto", Password: "Clave-Segura-2"})
	if err != nil {
		t.Fatalf("Create() del segundo devolvió error: %v", err)
	}

	oldToken, _, err := sessions.Create(ctx, first.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create() de la sesión devolvió error: %v", err)
	}
	if err := sessions.Lock(ctx, oldToken); err != nil {
		t.Fatalf("Lock() devolvió error: %v", err)
	}

	newToken, session, err := sessions.Switch(ctx, oldToken, second.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("Switch() devolvió error: %v", err)
	}
	if session.UserID != second.ID {
		t.Errorf("la sesión nueva pertenece a %d, se esperaba %d", session.UserID, second.ID)
	}
	if _, err := sessions.Lookup(ctx, oldToken); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("la sesión anterior sigue vigente: error = %v, se esperaba ErrSessionInvalid", err)
	}
	if got, err := sessions.Lookup(ctx, newToken); err != nil || got.UserID != second.ID {
		t.Errorf("la sesión nueva no es válida: user=%d err=%v", got.UserID, err)
	}
}

func TestSwitchRejectsDisabledOrUnknownTarget(t *testing.T) {
	db := newDB(t)
	users, _ := newUsers(t, db)
	sessions := auth.NewSessionService(db, time.Hour)
	ctx := context.Background()

	first, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Ana", Password: "Clave-Segura-1"})
	if err != nil {
		t.Fatalf("Create() del primero devolvió error: %v", err)
	}
	disabled, err := users.Create(ctx, 0, auth.CreateUserInput{Username: uniqueName(), FullName: "Beto", Password: "Clave-Segura-2"})
	if err != nil {
		t.Fatalf("Create() del segundo devolvió error: %v", err)
	}
	if err := users.Disable(ctx, 0, disabled.ID); err != nil {
		t.Fatalf("Disable() devolvió error: %v", err)
	}

	token, _, err := sessions.Create(ctx, first.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create() de la sesión devolvió error: %v", err)
	}
	if _, _, err := sessions.Switch(ctx, token, disabled.ID, "127.0.0.1"); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("Switch() a una cuenta desactivada: error = %v, se esperaba ErrSessionInvalid", err)
	}
	if _, _, err := sessions.Switch(ctx, token, 99999, "127.0.0.1"); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("Switch() a un usuario inexistente: error = %v, se esperaba ErrSessionInvalid", err)
	}
}

// --- Reutilización de nombres de usuario (T1.21) ---

// TestUsernameCannotBeReusedAfterDisable impide que una cuenta nueva herede el
// nombre de una desactivada: los registros históricos quedarían atribuidos a la
// persona equivocada.
func TestUsernameCannotBeReusedAfterDisable(t *testing.T) {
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
	if _, err := users.Create(ctx, 0, auth.CreateUserInput{Username: name, FullName: "Otra persona", Password: "Clave-Segura-2"}); !errors.Is(err, auth.ErrUsernameTaken) {
		t.Errorf("Create() reutilizó el nombre de una cuenta desactivada: error = %v, se esperaba ErrUsernameTaken", err)
	}
}
