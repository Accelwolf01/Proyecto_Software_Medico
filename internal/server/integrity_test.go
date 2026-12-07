package server_test

import (
	"context"
	"net/http"
	"testing"
)

// TestAuditVerifyRequiresAuditPermission: el reporte de integridad es una
// capacidad de auditoría; sin el permiso responde 403.
func TestAuditVerifyRequiresAuditPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)
	roleID := h.createRole(t, admin, "Solo pacientes", "", []string{"patients.read"})
	h.createUser(t, admin, "sola", "Clave-Segura-1", roleID)
	cookie := h.login(t, "sola", "Clave-Segura-1")

	rec := h.request(t, http.MethodGet, "/api/audit/verify", "", cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestAuditVerifyReportsCleanAndDetectsTampering: con datos sanos el reporte dice
// ok; tras una edición hecha por fuera de la aplicación, dice que no.
func TestAuditVerifyReportsCleanAndDetectsTampering(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	clean := h.request(t, http.MethodGet, "/api/audit/verify", "", admin)
	if clean.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d (%s)", clean.Code, http.StatusOK, clean.Body.String())
	}
	if body := decodeMap(t, clean); body["ok"] != true {
		t.Fatalf("ok = %v, se esperaba true con datos sanos (%s)", body["ok"], clean.Body.String())
	}

	// Edición por fuera de la aplicación: se quita el disparador de inmutabilidad
	// y se altera el contenido de un evento de la bitácora.
	ctx := context.Background()
	if _, err := h.db.ExecContext(ctx, "DROP TRIGGER audit_log_no_update"); err != nil {
		t.Fatalf("no se pudo quitar el disparador para simular la edición: %v", err)
	}
	if _, err := h.db.ExecContext(ctx,
		"UPDATE audit_log SET action = 'falsificado' WHERE id = (SELECT MIN(id) FROM audit_log)"); err != nil {
		t.Fatalf("no se pudo alterar la bitácora: %v", err)
	}

	broken := h.request(t, http.MethodGet, "/api/audit/verify", "", admin)
	if broken.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d (%s)", broken.Code, http.StatusOK, broken.Body.String())
	}
	if body := decodeMap(t, broken); body["ok"] != false {
		t.Fatalf("ok = %v, se esperaba false tras alterar la bitácora (%s)", body["ok"], broken.Body.String())
	}
}
