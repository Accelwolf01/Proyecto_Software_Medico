package server_test

import (
	"net/http"
	"testing"
)

// TestUpdateStatusRequiresSession: el aviso de versión es para gente que ya está
// adentro; sin sesión no se expone ni la versión del servidor.
func TestUpdateStatusRequiresSession(t *testing.T) {
	h := newAPI(t)
	h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/system/update", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusUnauthorized)
	}
}

// TestUpdateStatusDisabledWithoutChecker: si el arranque no configuró la fuente
// de versiones, la pantalla recibe un estado apagado y no un error.
func TestUpdateStatusDisabledWithoutChecker(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/system/update", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := decodeMap(t, rec)
	if body["disabled"] != true {
		t.Errorf("disabled = %v, se esperaba true", body["disabled"])
	}
	if body["available"] != false {
		t.Errorf("available = %v, se esperaba false", body["available"])
	}
	if body["current"] != "test" {
		t.Errorf("current = %v, se esperaba test", body["current"])
	}
}
