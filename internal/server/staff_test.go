package server_test

import (
	"net/http"
	"testing"
)

// TestUserSpecialtiesEndpoints cubre la asignación de especialidades de una
// cuenta: qué ejerce cada quien es lo que decide si aparece en la agenda.
func TestUserSpecialtiesEndpoints(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	rol := h.createRole(t, admin, "Profesional", "professional", nil)
	userID := h.createUser(t, admin, "doctor", "Clave-Segura-1", rol)

	put := h.request(t, http.MethodPut, "/api/users/"+itoa(userID)+"/specialties",
		`{"codes":["medicine"]}`, admin)
	if put.Code != http.StatusOK {
		t.Fatalf("asignar especialidad: código = %d (%s)", put.Code, put.Body.String())
	}

	get := h.request(t, http.MethodGet, "/api/users/"+itoa(userID)+"/specialties", "", admin)
	if get.Code != http.StatusOK {
		t.Fatalf("leer especialidades: código = %d (%s)", get.Code, get.Body.String())
	}
	body := decodeMap(t, get)
	asignadas, _ := body["assigned"].([]any)
	if len(asignadas) != 1 || asignadas[0] != "medicine" {
		t.Errorf("assigned = %v, se esperaba [medicine]", asignadas)
	}
	if disponibles, _ := body["available"].([]any); len(disponibles) == 0 {
		t.Errorf("available vino vacío: %s", get.Body.String())
	}

	// El listado de usuarios también trae las especialidades, para no pedirlas
	// cuenta por cuenta.
	listado := decodeMap(t, h.request(t, http.MethodGet, "/api/users", "", admin))
	for _, item := range listado["users"].([]any) {
		usuario, _ := item.(map[string]any)
		if usuario["username"] == "doctor" {
			if codes, _ := usuario["specialties"].([]any); len(codes) != 1 || codes[0] != "medicine" {
				t.Errorf("specialties en el listado = %v, se esperaba [medicine]", codes)
			}
		}
	}

	// Un código inexistente se rechaza y no deja nada guardado.
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(userID)+"/specialties",
		`{"codes":["inventada"]}`, admin); rec.Code == http.StatusOK {
		t.Errorf("asignar una especialidad inexistente debía fallar: %s", rec.Body.String())
	}
}

// TestUserSpecialtiesRequireUsersUpdate: cambiar especialidades exige el permiso
// de edición de usuarios; leerlas, el de lectura.
func TestUserSpecialtiesRequireUsersUpdate(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	objetivo := h.createUser(t, admin, "doctor", "Clave-Segura-1", 0)

	lector := h.createRole(t, admin, "Solo lectura", "", []string{"users.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-2", lector)
	sesion := h.login(t, "lector", "Clave-Segura-2")

	if rec := h.request(t, http.MethodGet, "/api/users/"+itoa(objetivo)+"/specialties", "", sesion); rec.Code != http.StatusOK {
		t.Errorf("leer con users.read: código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(objetivo)+"/specialties",
		`{"codes":["medicine"]}`, sesion); rec.Code != http.StatusForbidden {
		t.Errorf("asignar sin users.update: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestAdminResetsUserPassword: quien administra cuentas puede restablecer una
// contraseña. La anterior deja de valer y la sesión abierta se cierra.
func TestAdminResetsUserPassword(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	userID := h.createUser(t, admin, "doctor", "Clave-Vieja-1", 0)
	viejaSesion := h.login(t, "doctor", "Clave-Vieja-1")

	rec := h.request(t, http.MethodPut, "/api/users/"+itoa(userID)+"/password",
		`{"password":"Clave-Nueva-2"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("restablecer: código = %d (%s)", rec.Code, rec.Body.String())
	}

	if rec := h.request(t, http.MethodPost, "/api/login",
		`{"username":"doctor","password":"Clave-Vieja-1"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("la contraseña anterior sigue valiendo: código = %d", rec.Code)
	}
	if rec := h.request(t, http.MethodGet, "/api/me", "", viejaSesion); rec.Code != http.StatusUnauthorized {
		t.Errorf("la sesión anterior sigue viva: código = %d", rec.Code)
	}
	h.login(t, "doctor", "Clave-Nueva-2")
}

// TestResetPasswordRequiresUsersUpdate: sin el permiso de edición de usuarios no
// se puede cambiar la contraseña de nadie.
func TestResetPasswordRequiresUsersUpdate(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	objetivo := h.createUser(t, admin, "doctor", "Clave-Segura-1", 0)

	lector := h.createRole(t, admin, "Solo lectura", "", []string{"users.read"})
	h.createUser(t, admin, "lector", "Clave-Segura-2", lector)
	sesion := h.login(t, "lector", "Clave-Segura-2")

	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(objetivo)+"/password",
		`{"password":"Otra-Clave-3"}`, sesion); rec.Code != http.StatusForbidden {
		t.Errorf("restablecer sin users.update: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(objetivo)+"/password",
		`{"password":""}`, admin); rec.Code != http.StatusBadRequest {
		t.Errorf("contraseña vacía: código = %d, se esperaba %d", rec.Code, http.StatusBadRequest)
	}
}

// TestUserChangesOwnPassword: el usuario autenticado puede cambiar su propia
// contraseña usando /api/me/password. Requiere la contraseña actual.
func TestUserChangesOwnPassword(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	h.createUser(t, admin, "usuario", "Clave-Actual-1", 0)
	sesion := h.login(t, "usuario", "Clave-Actual-1")

	rec := h.request(t, http.MethodPut, "/api/me/password",
		`{"old_password":"Clave-Actual-1","new_password":"Clave-Nueva-2"}`, sesion)
	if rec.Code != http.StatusOK {
		t.Fatalf("cambiar propia contraseña: código = %d (%s)", rec.Code, rec.Body.String())
	}

	// La antigua ya no funciona
	if rec := h.request(t, http.MethodPost, "/api/login",
		`{"username":"usuario","password":"Clave-Actual-1"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("la contraseña anterior sigue valiendo: código = %d", rec.Code)
	}
	// La nueva sí funciona
	h.login(t, "usuario", "Clave-Nueva-2")
}

// TestChangeOwnPasswordRejectsWrongOld: contraseña actual incorrecta falla.
func TestChangeOwnPasswordRejectsWrongOld(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	h.createUser(t, admin, "usuario", "Clave-Actual-1", 0)
	sesion := h.login(t, "usuario", "Clave-Actual-1")

	rec := h.request(t, http.MethodPut, "/api/me/password",
		`{"old_password":"Mala-Clave-0","new_password":"Clave-Nueva-2"}`, sesion)
	// ErrInvalidCredentials → 401
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("contraseña actual incorrecta: código = %d, se esperaba %d", rec.Code, http.StatusUnauthorized)
	}
}

// TestChangeOwnPasswordRejectsShortNew: la nueva debe cumplir longitud mínima.
func TestChangeOwnPasswordRejectsShortNew(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	h.createUser(t, admin, "usuario", "Clave-Actual-1", 0)
	sesion := h.login(t, "usuario", "Clave-Actual-1")

	rec := h.request(t, http.MethodPut, "/api/me/password",
		`{"old_password":"Clave-Actual-1","new_password":"corta"}`, sesion)
	// ErrInvalidInput → 422
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("contraseña nueva corta: código = %d, se esperaba %d", rec.Code, http.StatusUnprocessableEntity)
	}
}

// TestChangeOwnPasswordRequiresAuth: sin sesión no se puede cambiar.
func TestChangeOwnPasswordRequiresAuth(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	h.createUser(t, admin, "usuario", "Clave-Actual-1", 0)

	rec := h.request(t, http.MethodPut, "/api/me/password",
		`{"old_password":"Clave-Actual-1","new_password":"Clave-Nueva-2"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("sin autenticación: código = %d, se esperaba %d", rec.Code, http.StatusUnauthorized)
	}
}
