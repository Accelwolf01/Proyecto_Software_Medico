package server_test

import (
	"net/http"
	"testing"
)

// TestSetupCreatesInitialSystem cubre el arranque completo: además del
// administrador, quedan los roles de trabajo, las cuentas genéricas y los
// pacientes de demostración cuando se piden.
func TestSetupCreatesInitialSystem(t *testing.T) {
	h := newAPIWithProvision(t)
	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"server","profile":"medical","full_name":"Admin","username":"admin","password":"Clave-Segura-1","demo":true}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)

	accounts, _ := body["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("cuentas genéricas = %d, se esperaban 2 (%s)", len(accounts), rec.Body.String())
	}
	var doctorPassword string
	for _, item := range accounts {
		account, _ := item.(map[string]any)
		switch account["username"] {
		case "doctor":
			doctorPassword, _ = account["password"].(string)
			if account["role"] != "Médico" {
				t.Errorf("rol del médico = %v", account["role"])
			}
		case "secretaria":
			if account["role"] != "Secretaría" {
				t.Errorf("rol de secretaría = %v", account["role"])
			}
		default:
			t.Errorf("cuenta inesperada: %v", account["username"])
		}
	}
	if doctorPassword == "" {
		t.Fatalf("el médico no vino con contraseña inicial: %s", rec.Body.String())
	}
	if body["demo_patients"] != float64(5) {
		t.Errorf("demo_patients = %v, se esperaban 5", body["demo_patients"])
	}

	// La cuenta genérica puede iniciar sesión con la contraseña que se mostró.
	doctor := h.login(t, "doctor", doctorPassword)
	if rec := h.request(t, http.MethodGet, "/api/patients", "", doctor); rec.Code != http.StatusOK {
		t.Errorf("el médico no puede listar pacientes: código = %d (%s)", rec.Code, rec.Body.String())
	}

	// La secretaría no aparece como profesional de la agenda; el médico, sí.
	admin := cookieFrom(t, rec)
	professionals := decodeMap(t, h.request(t, http.MethodGet, "/api/appointments/professionals", "", admin))
	nombres := map[string]bool{}
	for _, item := range professionals["professionals"].([]any) {
		profesional, _ := item.(map[string]any)
		nombres[profesional["full_name"].(string)] = true
	}
	if !nombres["Doctor Genérico"] {
		t.Errorf("el médico no aparece entre los profesionales: %v", nombres)
	}
	if nombres["Secretaría Genérica"] {
		t.Errorf("la secretaría no debería aparecer como profesional: %v", nombres)
	}

	// Los cinco pacientes de demostración quedaron en el padrón.
	pacientes := decodeMap(t, h.request(t, http.MethodGet, "/api/patients", "", admin))
	if total := len(pacientes["patients"].([]any)); total != 5 {
		t.Errorf("pacientes = %d, se esperaban 5", total)
	}
}

// TestSetupWithoutDemoLeavesTheStructure: sin la casilla, la estructura inicial
// existe igual y no entra ninguna historia de prueba.
func TestSetupWithoutDemoLeavesTheStructure(t *testing.T) {
	h := newAPIWithProvision(t)
	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"server","profile":"medical","full_name":"Admin","username":"admin","password":"Clave-Segura-1"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	if accounts, _ := body["accounts"].([]any); len(accounts) != 2 {
		t.Errorf("cuentas genéricas = %d, se esperaban 2", len(accounts))
	}
	if body["demo_patients"] != float64(0) {
		t.Errorf("demo_patients = %v, se esperaban 0", body["demo_patients"])
	}

	admin := cookieFrom(t, rec)
	pacientes := decodeMap(t, h.request(t, http.MethodGet, "/api/patients", "", admin))
	if total := len(pacientes["patients"].([]any)); total != 0 {
		t.Errorf("pacientes = %d, se esperaban 0", total)
	}
}
