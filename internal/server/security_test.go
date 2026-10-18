package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// --- Auxiliares de administración ---

// createRole crea un rol desde una plantilla o con permisos explícitos y
// devuelve su identificador.
func (h *harness) createRole(t *testing.T, cookie *http.Cookie, name, preset string, permissions []string) int64 {
	t.Helper()
	body := `{"name":"` + name + `"}`
	if preset != "" {
		body = `{"name":"` + name + `","preset_key":"` + preset + `"}`
	}
	if permissions != nil {
		body = `{"name":"` + name + `","permissions":[`
		for i, permission := range permissions {
			if i > 0 {
				body += ","
			}
			body += `"` + permission + `"`
		}
		body += `]}`
	}
	rec := h.request(t, http.MethodPost, "/api/roles", body, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("crear rol %q: código = %d, se esperaba %d (%s)", name, rec.Code, http.StatusCreated, rec.Body.String())
	}
	role, _ := decodeMap(t, rec)["role"].(map[string]any)
	id, _ := role["id"].(float64)
	return int64(id)
}

// createUser crea una cuenta con rol y devuelve su identificador.
func (h *harness) createUser(t *testing.T, cookie *http.Cookie, username, password string, roleID int64) int64 {
	t.Helper()
	body := `{"username":"` + username + `","full_name":"` + username + `","password":"` + password + `","role_id":` + itoa(roleID) + `}`
	rec := h.request(t, http.MethodPost, "/api/users", body, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("crear usuario %q: código = %d, se esperaba %d (%s)", username, rec.Code, http.StatusCreated, rec.Body.String())
	}
	user, _ := decodeMap(t, rec)["user"].(map[string]any)
	id, _ := user["id"].(float64)
	return int64(id)
}

// --- Permisos de rol y denegación por defecto ---

func TestRolesRequireTheirOwnPermission(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	h.createUser(t, admin, "secre", "Clave-Segura-1", roleID)
	secretary := h.login(t, "secre", "Clave-Segura-1")

	rec := h.request(t, http.MethodGet, "/api/roles", "", secretary)
	if rec.Code != http.StatusForbidden {
		t.Errorf("GET /api/roles sin roles.read: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	rec = h.request(t, http.MethodPost, "/api/roles", `{"name":"Otro"}`, secretary)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST /api/roles sin roles.manage: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestSecretaryCannotOpenClinicalRecordsEvenDirectly es la prueba negativa
// obligatoria del escenario: la secretaría no recibe el permiso clínico ni por
// rol ni por la API, y la ruta de accesos responde 403 aunque conozca la URL.
func TestSecretaryCannotOpenClinicalRecordsEvenDirectly(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	h.createUser(t, admin, "secre", "Clave-Segura-1", roleID)
	secretary := h.login(t, "secre", "Clave-Segura-1")

	body := decodeMap(t, h.request(t, http.MethodGet, "/api/me", "", secretary))
	grants, _ := body["permissions"].([]any)
	for _, grant := range grants {
		if grant == "clinical.records.read" || grant == "clinical.records.write" {
			t.Fatalf("la secretaría recibió un permiso clínico: %v", grant)
		}
	}

	rec := h.request(t, http.MethodGet, "/api/clinical/records/paciente-1/access", "", secretary)
	if rec.Code != http.StatusForbidden {
		t.Errorf("acceso directo: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

// TestDeniedOverrideBeatsRoleGrant comprueba la regla de precedencia: una
// excepción denegada gana sobre el permiso del rol.
func TestDeniedOverrideBeatsRoleGrant(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Auditoría clínica", "", []string{"audit.patient_access"})
	userID := h.createUser(t, admin, "auditora", "Clave-Segura-1", roleID)
	auditor := h.login(t, "auditora", "Clave-Segura-1")

	rec := h.request(t, http.MethodGet, "/api/clinical/records/paciente-1/access", "", auditor)
	if rec.Code != http.StatusOK {
		t.Fatalf("con el permiso del rol: código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}

	deny := `{"permission":"audit.patient_access","effect":"deny","reason":"prueba"}`
	rec = h.request(t, http.MethodPut, "/api/users/"+itoa(userID)+"/overrides", deny, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("crear la denegación: código = %d (%s)", rec.Code, rec.Body.String())
	}

	rec = h.request(t, http.MethodGet, "/api/clinical/records/paciente-1/access", "", auditor)
	if rec.Code != http.StatusForbidden {
		t.Errorf("con denegación explícita: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

func TestAuditRequiresAuditReadAndExportRequiresExport(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	// Un rol con auditoría pero sin exportación.
	roleID := h.createRole(t, admin, "Auditor", "", []string{"audit.read"})
	h.createUser(t, admin, "auditor", "Clave-Segura-1", roleID)
	auditor := h.login(t, "auditor", "Clave-Segura-1")

	if rec := h.request(t, http.MethodGet, "/api/audit", "", auditor); rec.Code != http.StatusOK {
		t.Errorf("GET /api/audit con audit.read: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/audit/export", "", auditor); rec.Code != http.StatusForbidden {
		t.Errorf("GET /api/audit/export sin data.export: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
	if rec := h.request(t, http.MethodGet, "/api/audit/export", "", admin); rec.Code != http.StatusOK {
		t.Errorf("GET /api/audit/export como superadministrador: código = %d (%s)", rec.Code, rec.Body.String())
	}
}

// TestExportIsAudited comprueba que sacar datos deja rastro, con su propia
// acción y sin incluir el contenido exportado.
func TestExportIsAudited(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/audit/export", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("exportación: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Errorf("Content-Type = %q, se esperaba text/csv", rec.Header().Get("Content-Type"))
	}

	var count int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action = 'audit.export'").Scan(&count); err != nil {
		t.Fatalf("no se pudo consultar la bitácora: %v", err)
	}
	if count != 1 {
		t.Errorf("eventos audit.export = %d, se esperaba 1", count)
	}
}

// TestAuditFilterByActorAndDateRange comprueba el filtro de la vista por
// usuario y por rango de fechas, que es lo que permite responder "qué hizo
// esta persona" (T1.27).
func TestAuditFilterByActorAndDateRange(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	roleID := h.createRole(t, admin, "Secretaría", "", []string{"patients.read"})
	otherID := h.createUser(t, admin, "otra", "Clave-Segura-1", roleID)

	// La bitácora rechaza modificaciones y borrados, no inserciones: sembrar
	// fechas conocidas evita depender del reloj para probar el rango.
	if _, err := h.db.Exec(`INSERT INTO audit_log (occurred_at, actor_id, action, entity_type, entity_id) VALUES
		('2025-01-10T12:00:00Z', ?, 'patient.read', 'patient', 'p1'),
		('2025-02-10T12:00:00Z', ?, 'patient.read', 'patient', 'p2'),
		('2025-03-10T12:00:00Z', ?, 'patient.read', 'patient', 'p3')`, adminID, otherID, adminID); err != nil {
		t.Fatalf("no se pudieron sembrar eventos: %v", err)
	}

	pacientes := func(query string) []string {
		rec := h.request(t, http.MethodGet, "/api/audit?"+query, "", admin)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/audit?%s: código = %d (%s)", query, rec.Code, rec.Body.String())
		}
		body := decodeMap(t, rec)
		events, _ := body["events"].([]any)
		var ids []string
		for _, item := range events {
			evento, _ := item.(map[string]any)
			if evento["action"] == "patient.read" {
				ids = append(ids, evento["entity_id"].(string))
			}
		}
		return ids
	}

	if got := pacientes("action=patient.read&since=2025-02-01&until=2025-02-28"); !iguales(got, []string{"p2"}) {
		t.Errorf("rango de fechas: %v, se esperaba [p2]", got)
	}
	if got := pacientes("action=patient.read&actor_id=" + itoa(adminID)); !iguales(got, []string{"p3", "p1"}) {
		t.Errorf("filtro por usuario: %v, se esperaba [p3 p1]", got)
	}
	if got := pacientes("action=patient.read&since=no-es-una-fecha"); len(got) != 3 {
		t.Errorf("fecha inválida: %v, se esperaban los 3 eventos", got)
	}
}

// TestPatientAccessListsReadsOfThatPatient comprueba que la consulta de accesos
// devuelve solo las lecturas del paciente pedido, con su actor y sin mezclar
// otras historias (T1.24).
func TestPatientAccessListsReadsOfThatPatient(t *testing.T) {
	h := newAPI(t)
	admin, adminID := h.setupSuperadmin(t)
	roleID := h.createRole(t, admin, "Auditoría clínica", "", []string{"audit.patient_access"})
	auditorID := h.createUser(t, admin, "auditora", "Clave-Segura-1", roleID)
	auditor := h.login(t, "auditora", "Clave-Segura-1")

	if _, err := h.db.Exec(`INSERT INTO audit_log (occurred_at, actor_id, action, entity_type, entity_id) VALUES
		('2025-04-01T10:00:00Z', ?, 'patient.read', 'patient', 'p1'),
		('2025-04-01T10:05:00Z', ?, 'patient.read', 'patient', 'p1'),
		('2025-04-01T10:10:00Z', ?, 'patient.read', 'patient', 'p2')`,
		adminID, auditorID, adminID); err != nil {
		t.Fatalf("no se pudieron sembrar accesos: %v", err)
	}

	rec := h.request(t, http.MethodGet, "/api/clinical/records/p1/access", "", auditor)
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	if count, _ := body["count"].(float64); count != 2 {
		t.Errorf("count = %v, se esperaba 2", body["count"])
	}
	accesses, _ := body["accesses"].([]any)
	var pacientes, actores []string
	for _, item := range accesses {
		acceso, _ := item.(map[string]any)
		pacientes = append(pacientes, acceso["entity_id"].(string))
		actores = append(actores, acceso["actor"].(string))
	}
	if !iguales(pacientes, []string{"p1", "p1"}) {
		t.Errorf("pacientes = %v, se esperaba [p1 p1]", pacientes)
	}
	if !iguales(actores, []string{"auditora", "Admin"}) {
		t.Errorf("actores = %v, se esperaba [auditora Admin]", actores)
	}
}

func iguales(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNavigationFollowsPermissions(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/me", "", admin)
	body := decodeMap(t, rec)
	navigation, _ := body["navigation"].([]any)
	keys := map[string]bool{}
	for _, item := range navigation {
		module, _ := item.(map[string]any)
		keys[module["key"].(string)] = true
	}
	for _, expected := range []string{"users", "roles", "clinical", "audit"} {
		if !keys[expected] {
			t.Errorf("la navegación del superadministrador no incluye %q: %v", expected, keys)
		}
	}

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	h.createUser(t, admin, "secre", "Clave-Segura-1", roleID)
	secretary := h.login(t, "secre", "Clave-Segura-1")
	body = decodeMap(t, h.request(t, http.MethodGet, "/api/me", "", secretary))
	navigation, _ = body["navigation"].([]any)
	keys = map[string]bool{}
	for _, item := range navigation {
		module, _ := item.(map[string]any)
		keys[module["key"].(string)] = true
	}
	// La secretaría administra pacientes y agenda, y nada más: ni clínica, ni
	// auditoría, ni roles, ni usuarios.
	for _, expected := range []string{"patients", "appointments"} {
		if !keys[expected] {
			t.Errorf("la navegación de la secretaría no incluye %q: %v", expected, keys)
		}
	}
	for _, forbidden := range []string{"clinical", "audit", "roles", "users"} {
		if keys[forbidden] {
			t.Errorf("la navegación de la secretaría incluye %q: %v", forbidden, keys)
		}
	}
}

// --- Bloqueo y cambio de usuario ---

func TestLockedSessionBlocksOperationsButAllowsUnlock(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	if rec := h.request(t, http.MethodPost, "/api/session/lock", "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("bloquear: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/users", "", admin); rec.Code != http.StatusLocked {
		t.Errorf("con sesión bloqueada: código = %d, se esperaba %d", rec.Code, http.StatusLocked)
	}
	body := decodeMap(t, h.request(t, http.MethodGet, "/api/me", "", admin))
	if body["locked"] != true {
		t.Errorf("/api/me locked = %v, se esperaba true", body["locked"])
	}
	if rec := h.request(t, http.MethodPost, "/api/session/unlock", "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("desbloquear: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/users", "", admin); rec.Code != http.StatusOK {
		t.Errorf("tras desbloquear: código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
}

func TestSwitchWithPINChangesIdentity(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	userID := h.createUser(t, admin, "secre", "Clave-Segura-1", roleID)
	if err := h.users.SetPIN(context.Background(), userID, userID, "4821"); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	if rec := h.request(t, http.MethodPost, "/api/session/lock", "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("bloquear: código = %d", rec.Code)
	}

	rec := h.request(t, http.MethodPost, "/api/session/switch", `{"user_id":`+itoa(userID)+`,"pin":"4821"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("cambiar de usuario: código = %d (%s)", rec.Code, rec.Body.String())
	}
	switched := cookieFrom(t, rec)
	body := decodeMap(t, h.request(t, http.MethodGet, "/api/me", "", switched))
	user, _ := body["user"].(map[string]any)
	if user["username"] != "secre" {
		t.Errorf("tras el cambio, el usuario es %v, se esperaba secre", user["username"])
	}

	// La cookie anterior quedó cerrada.
	old := h.request(t, http.MethodGet, "/api/me", "", admin)
	if old.Code != http.StatusUnauthorized {
		t.Errorf("la sesión anterior sigue vigente: código = %d, se esperaba %d", old.Code, http.StatusUnauthorized)
	}
}

func TestWrongPINIsRejectedAndRateLimited(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	userID := h.createUser(t, admin, "secre", "Clave-Segura-1", roleID)
	if err := h.users.SetPIN(context.Background(), userID, userID, "4821"); err != nil {
		t.Fatalf("SetPIN() devolvió error: %v", err)
	}

	if rec := h.request(t, http.MethodPost, "/api/session/lock", "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("bloquear: código = %d", rec.Code)
	}

	body := `{"user_id":` + itoa(userID) + `,"pin":"0000"}`
	for attempt := 1; attempt <= 5; attempt++ {
		rec := h.request(t, http.MethodPost, "/api/session/switch", body, admin)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("intento %d: código = %d, se esperaba %d", attempt, rec.Code, http.StatusUnauthorized)
		}
	}
	rec := h.request(t, http.MethodPost, "/api/session/switch", body, admin)
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("tras cinco fallos: código = %d, se esperaba %d", rec.Code, http.StatusTooManyRequests)
	}
}

func TestPINIsHashedAndNeverExposed(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	const pin = "7391"
	if rec := h.request(t, http.MethodPut, "/api/me/pin", `{"pin":"`+pin+`"}`, admin); rec.Code != http.StatusNoContent {
		t.Fatalf("definir PIN: código = %d (%s)", rec.Code, rec.Body.String())
	}

	var stored string
	if err := h.db.QueryRow("SELECT pin_hash FROM users WHERE username = 'admin'").Scan(&stored); err != nil {
		t.Fatalf("no se pudo leer el PIN: %v", err)
	}
	if stored == pin || !strings.HasPrefix(stored, "$argon2id$") {
		t.Errorf("el PIN guardado no es un hash argon2id: %q", stored)
	}

	var leaked int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE details LIKE ? OR before_hash LIKE ? OR after_hash LIKE ?",
		"%"+pin+"%", "%"+pin+"%", "%"+pin+"%").Scan(&leaked); err != nil {
		t.Fatalf("no se pudo consultar la bitácora: %v", err)
	}
	if leaked != 0 {
		t.Errorf("la bitácora contiene el PIN en %d filas", leaked)
	}
}

// --- Roles como datos ---

func TestRoleCreatedFromPresetCanBeAdjusted(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Secretaría", "secretary", nil)
	rec := h.request(t, http.MethodGet, "/api/roles/"+itoa(roleID), "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("leer rol: código = %d (%s)", rec.Code, rec.Body.String())
	}
	role, _ := decodeMap(t, rec)["role"].(map[string]any)
	grants, _ := role["permissions"].([]any)
	for _, grant := range grants {
		if strings.HasPrefix(grant.(string), "clinical.records.") {
			t.Fatalf("la plantilla de secretaría incluye un permiso clínico: %v", grant)
		}
	}

	update := `{"permissions":["users.read","audit.read"]}`
	if rec := h.request(t, http.MethodPut, "/api/roles/"+itoa(roleID), update, admin); rec.Code != http.StatusOK {
		t.Fatalf("editar rol: código = %d (%s)", rec.Code, rec.Body.String())
	}
	role = decodeMap(t, h.request(t, http.MethodGet, "/api/roles/"+itoa(roleID), "", admin))["role"].(map[string]any)
	grants, _ = role["permissions"].([]any)
	if len(grants) != 2 {
		t.Errorf("tras editar, el rol tiene %d permisos, se esperaban 2: %v", len(grants), grants)
	}

	var audited int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action IN ('role.create','role.update')").Scan(&audited); err != nil {
		t.Fatalf("no se pudo consultar la bitácora: %v", err)
	}
	if audited != 2 {
		t.Errorf("eventos de rol = %d, se esperaban 2", audited)
	}
}

func TestEffectiveExplainsWhereEachPermissionComesFrom(t *testing.T) {
	h := newAPI(t)
	admin, _ := h.setupSuperadmin(t)

	roleID := h.createRole(t, admin, "Enfermería", "", []string{"users.read"})
	userID := h.createUser(t, admin, "enfermera", "Clave-Segura-1", roleID)
	override := `{"permission":"audit.read","effect":"allow","reason":"guardia"}`
	if rec := h.request(t, http.MethodPut, "/api/users/"+itoa(userID)+"/overrides", override, admin); rec.Code != http.StatusOK {
		t.Fatalf("crear excepción: código = %d (%s)", rec.Code, rec.Body.String())
	}

	rec := h.request(t, http.MethodGet, "/api/users/"+itoa(userID)+"/effective", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("permisos efectivos: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	items, _ := body["effective"].([]any)
	origins := map[string]string{}
	for _, item := range items {
		permission, _ := item.(map[string]any)
		origins[permission["key"].(string)] = permission["origin"].(string)
	}
	if origins["users.read"] != "role" {
		t.Errorf("origen de users.read = %q, se esperaba role", origins["users.read"])
	}
	if origins["audit.read"] != "override" {
		t.Errorf("origen de audit.read = %q, se esperaba override", origins["audit.read"])
	}
}
