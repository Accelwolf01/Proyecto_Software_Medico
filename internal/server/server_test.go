package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/server"
)

// stubPinger permite controlar, sin una base real, si la dependencia crítica
// responde o falla.
type stubPinger struct{ err error }

func (s stubPinger) Ping(context.Context) error { return s.err }

func newTestServer(pinger server.Pinger) http.Handler {
	return server.New(server.Options{
		DB:      pinger,
		Static:  fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html><body>Sistema de Consultorios</body></html>")}},
		Version: "test",
	})
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("la respuesta no es JSON válido: %v (%s)", err, rec.Body.String())
	}
	return body
}

func TestHealthzReportsOK(t *testing.T) {
	rec := do(t, newTestServer(stubPinger{}), http.MethodGet, "/healthz")

	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	body := decode(t, rec)
	if body["status"] != "ok" {
		t.Errorf("status = %q, se esperaba %q", body["status"], "ok")
	}
	if body["version"] != "test" {
		t.Errorf("version = %q, se esperaba %q", body["version"], "test")
	}
}

func TestHealthzReportsUnavailable(t *testing.T) {
	rec := do(t, newTestServer(stubPinger{err: errors.New("base caída")}), http.MethodGet, "/healthz")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusServiceUnavailable)
	}
	if body := decode(t, rec); body["status"] != "unhealthy" {
		t.Errorf("status = %q, se esperaba %q", body["status"], "unhealthy")
	}
}

func TestHealthzRejectsNonGet(t *testing.T) {
	rec := do(t, newTestServer(stubPinger{}), http.MethodPost, "/healthz")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestRootServesWebShell(t *testing.T) {
	rec := do(t, newTestServer(stubPinger{}), http.MethodGet, "/")

	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q, se esperaba HTML", ct)
	}
	if !strings.Contains(rec.Body.String(), "Sistema de Consultorios") {
		t.Errorf("el cascarón no se sirvió: %s", rec.Body.String())
	}
}
