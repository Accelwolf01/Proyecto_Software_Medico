package server_test

import (
	"net/http"
	"testing"
)

// TestUserRoleCanBeChangedViaAPI: el rol de una cuenta existente se cambia por
// PATCH y el cambio rige en la siguiente petición, sin recrear el usuario.
func TestUserRoleCanBeChangedViaAPI(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	secretaria := h.createRole(t, admin, "Secretaría", "secretary", nil)
	profesional := h.createRole(t, admin, "Profesional", "professional", nil)
	userID := h.createUser(t, admin, "recepcion", "Clave-Segura-1", secretaria)

	rec := h.request(t, http.MethodPatch, "/api/users/"+itoa(userID),
		`{"full_name":"Recepción Nueva","role_id":`+itoa(profesional)+`}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("editar usuario: código = %d (%s)", rec.Code, rec.Body.String())
	}
	user, _ := decodeMap(t, rec)["user"].(map[string]any)
	if user["full_name"] != "Recepción Nueva" {
		t.Errorf("full_name = %v, se esperaba el nombre nuevo", user["full_name"])
	}
	if user["role_id"] != float64(profesional) {
		t.Errorf("role_id = %v, se esperaba %d", user["role_id"], profesional)
	}

	// El cambio se resuelve desde la base en cada petición: la misma cuenta ya
	// recibe los permisos del rol profesional.
	sesion := h.login(t, "recepcion", "Clave-Segura-1")
	me := decodeMap(t, h.request(t, http.MethodGet, "/api/me", "", sesion))
	permisos, _ := me["permissions"].([]any)
	encontrado := false
	for _, permiso := range permisos {
		if permiso == "clinical.records.read" {
			encontrado = true
		}
	}
	if !encontrado {
		t.Errorf("la cuenta no recibió los permisos del rol nuevo: %v", permisos)
	}
}

// TestUserRoleChangeRequiresUsersUpdate: sin users.update no se puede cambiar el
// rol, aunque se conozca el identificador de la cuenta.
func TestUserRoleChangeRequiresUsersUpdate(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	lector := h.createRole(t, admin, "Solo lectura", "", []string{"patients.read"})
	objetivo := h.createUser(t, admin, "objetivo", "Clave-Segura-1", lector)
	h.createUser(t, admin, "lector", "Clave-Segura-2", lector)
	sesion := h.login(t, "lector", "Clave-Segura-2")

	rec := h.request(t, http.MethodPatch, "/api/users/"+itoa(objetivo), `{"role_id":0}`, sesion)
	if rec.Code != http.StatusForbidden {
		t.Errorf("PATCH /api/users sin users.update: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}
