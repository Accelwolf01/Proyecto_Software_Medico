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
