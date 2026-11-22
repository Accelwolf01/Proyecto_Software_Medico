package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/appointments"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/historycopy"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/server"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// --- Servidor mínimo: solo salud y cascarón ---

type stubPinger struct{ err error }

func (s stubPinger) Ping(context.Context) error { return s.err }

func newShellServer(pinger server.Pinger) http.Handler {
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

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("la respuesta no es JSON válido: %v (%s)", err, rec.Body.String())
	}
	return body
}

func TestHealthzReportsOK(t *testing.T) {
	rec := do(t, newShellServer(stubPinger{}), http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	if body := decodeMap(t, rec); body["status"] != "ok" {
		t.Errorf("status = %v, se esperaba ok", body["status"])
	}
}

func TestHealthzReportsUnavailable(t *testing.T) {
	rec := do(t, newShellServer(stubPinger{err: errors.New("base caída")}), http.MethodGet, "/healthz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestHealthzRejectsNonGet(t *testing.T) {
	rec := do(t, newShellServer(stubPinger{}), http.MethodPost, "/healthz")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestRootServesWebShell(t *testing.T) {
	rec := do(t, newShellServer(stubPinger{}), http.MethodGet, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q, se esperaba HTML", ct)
	}
}

// --- Servidor con servicios reales: permisos, sesiones y auditoría ---

type harness struct {
	handler   http.Handler
	db        *sql.DB
	users     *auth.UserService
	dataDir   string
	clientDir string
}

func newAPI(t *testing.T) *harness {
	return newHarness(t, false)
}

// newAPIWithProvision construye el servidor con el aprovisionador real. El
// arranque normal crea roles y cuentas genéricas; las pruebas de otras áreas no
// lo necesitan y así no compiten por los mismos nombres.
func newAPIWithProvision(t *testing.T) *harness {
	return newHarness(t, true)
}

func newHarness(t *testing.T, withProvision bool) *harness {
	return newHarnessCon(t, withProvision, nil)
}

// newHarnessCon permite ajustar las opciones antes de construir el servidor.
// Lo usan las pruebas de emparejamiento, que inyectan el descubrimiento en vez
// de consultar la red local de verdad.
func newHarnessCon(t *testing.T, withProvision bool, ajustar func(*server.Options)) *harness {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}

	registry := permissions.NewRegistry()
	if err := registry.RegisterModules(permissions.ProductModules()...); err != nil {
		t.Fatalf("registrar módulos de producto: %v", err)
	}
	if err := registry.RegisterModules(permissions.Modules()...); err != nil {
		t.Fatalf("registrar módulos de permisos: %v", err)
	}
	if err := registry.RegisterModules(auth.Modules()...); err != nil {
		t.Fatalf("registrar módulos de usuarios: %v", err)
	}
	if err := registry.Register(permissions.ProductCapabilities()...); err != nil {
		t.Fatalf("registrar capacidades de producto: %v", err)
	}
	if err := registry.Register(auth.Capabilities()...); err != nil {
		t.Fatalf("registrar capacidades de usuarios: %v", err)
	}
	if err := registry.Register(permissions.Capabilities()...); err != nil {
		t.Fatalf("registrar capacidades de permisos: %v", err)
	}
	writer := audit.NewWriter(db)
	users := auth.NewUserService(db, writer)
	sessions := auth.NewSessionService(db, time.Hour)
	perms := permissions.NewService(db, registry, writer)
	fieldsSvc := fields.NewService(db, writer)
	catalogSvc := catalog.NewService(db, writer)
	patientsSvc := patients.NewService(db, fieldsSvc, writer)
	clinicalSvc := clinical.NewService(db, writer)
	templateSvc := clinical.NewTemplateService(db, writer)
	dataDir := t.TempDir()
	attachmentSvc := clinical.NewAttachmentService(db, dataDir, writer)
	appointmentSvc := appointments.NewService(db, writer)
	documentSvc := documents.NewService(db, writer)
	issuingSvc := documents.NewIssuingService(db, dataDir, documents.NewFPDFRenderer(), writer, attachmentSvc)
	deliverySvc := documents.NewDeliveryService(db, writer)
	historySvc := historycopy.NewService(db, dataDir, patientsSvc, clinicalSvc, attachmentSvc, writer)
	provisionSvc := provision.NewService(db, users, perms, catalogSvc, patientsSvc, clinicalSvc, documentSvc)

	opts := server.Options{
		DB:                server.DBPinger{DB: db},
		Static:            fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>Sistema de Consultorios</html>")}},
		Version:           "test",
		Users:             users,
		Sessions:          sessions,
		Perms:             perms,
		Auditor:           writer,
		AuditReader:       audit.NewReader(db),
		Patients:          patientsSvc,
		Fields:            fieldsSvc,
		Catalog:           catalogSvc,
		Clinical:          clinicalSvc,
		Templates:         templateSvc,
		Attachments:       attachmentSvc,
		Appointments:      appointmentSvc,
		Documents:         documentSvc,
		Issuing:           issuingSvc,
		Deliveries:        deliverySvc,
		HistoryDeliveries: historySvc,
		DataDir:           dataDir,
		ClientConfigDir:   t.TempDir(),
	}
	if withProvision {
		opts.Provision = provisionSvc
	}
	if ajustar != nil {
		ajustar(&opts)
	}
	h := server.New(opts)
	return &harness{handler: h, db: db, users: users, dataDir: dataDir, clientDir: opts.ClientConfigDir}
}

func (h *harness) request(t *testing.T, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func cookieFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "consultorios_session" {
			return c
		}
	}
	t.Fatalf("la respuesta no incluyó la cookie de sesión (cookies=%v)", rec.Result().Cookies())
	return nil
}

// setupSuperadmin ejecuta el arranque inicial y devuelve la cookie de sesión.
func (h *harness) setupSuperadmin(t *testing.T) (*http.Cookie, int64) {
	t.Helper()
	rec := h.request(t, http.MethodPost, "/api/setup", `{"mode":"server","profile":"mixed","full_name":"Admin","username":"admin","password":"Clave-Segura-1"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: código = %d, se esperaba %d (%s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	cookie := cookieFrom(t, rec)
	body := decodeMap(t, rec)
	user, _ := body["user"].(map[string]any)
	id, _ := user["id"].(float64)
	return cookie, int64(id)
}

func (h *harness) login(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	rec := h.request(t, http.MethodPost, "/api/login", `{"username":"`+username+`","password":"`+password+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	return cookieFrom(t, rec)
}

// TestSetupRequiredReported: sin usuarios, el sistema reporta que hay que crear
// el primer superadministrador.
func TestSetupRequiredReported(t *testing.T) {
	h := newAPI(t)
	rec := h.request(t, http.MethodGet, "/api/setup/status", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	if body := decodeMap(t, rec); body["setup_required"] != true {
		t.Errorf("setup_required = %v, se esperaba true", body["setup_required"])
	}
}

// TestProtectedRoutesBlockedBeforeSetup: antes del arranque inicial, ninguna
// otra ruta de la API responde.
func TestProtectedRoutesBlockedBeforeSetup(t *testing.T) {
	h := newAPI(t)
	rec := h.request(t, http.MethodGet, "/api/users", "", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d antes del arranque inicial", rec.Code, http.StatusConflict)
	}
}

func TestSetupCreatesFirstSuperadminAndLogsIn(t *testing.T) {
	h := newAPI(t)
	cookie, id := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/me", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/me: código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}
	body := decodeMap(t, rec)
	user, _ := body["user"].(map[string]any)
	if user["is_superadmin"] != true {
		t.Errorf("el primer usuario no es superadministrador: %v", user)
	}

	status := h.request(t, http.MethodGet, "/api/setup/status", "", nil)
	if got := decodeMap(t, status)["setup_required"]; got != false {
		t.Errorf("tras el arranque inicial, setup_required = %v, se esperaba false", got)
	}
	if id == 0 {
		t.Error("el identificador del superadministrador es cero")
	}
}

func TestSetupRefusedWhenAlreadyCompleted(t *testing.T) {
	h := newAPI(t)
	h.setupSuperadmin(t)

	rec := h.request(t, http.MethodPost, "/api/setup", `{"mode":"server","profile":"mixed","full_name":"Otro","username":"otro","password":"Clave-Segura-2"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusConflict)
	}
}

func TestApiRequiresSession(t *testing.T) {
	h := newAPI(t)
	h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/users", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusUnauthorized)
	}
}

// TestDefaultDenyForUserWithoutPermission es la prueba negativa obligatoria: un
// usuario sin permiso no puede ejecutar la acción llamando la API directamente.
func TestDefaultDenyForUserWithoutPermission(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Secretaria","username":"secretaria","password":"Clave-Segura-2"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}

	secretaria := h.login(t, "secretaria", "Clave-Segura-2")
	rec := h.request(t, http.MethodGet, "/api/users", "", secretaria)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("código = %d, se esperaba %d: un usuario sin permiso accedió a la API", rec.Code, http.StatusForbidden)
	}
}

func TestSuperadminCanListUsers(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodGet, "/api/users", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
}

// TestGrantOverrideUnlocksRouteAndDenyLocksIt cubre el demostrable de la fase:
// sin permiso no se ve la pantalla, con la concesión aparece, y una denegación
// explícita vuelve a bloquear.
func TestGrantOverrideUnlocksRouteAndDenyLocksIt(t *testing.T) {
	h := newAPI(t)
	adminCookie, _ := h.setupSuperadmin(t)

	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Secretaria","username":"secretaria","password":"Clave-Segura-2"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}
	created := decodeMap(t, create)
	user, _ := created["user"].(map[string]any)
	secretariaID := int64(user["id"].(float64))

	secretaria := h.login(t, "secretaria", "Clave-Segura-2")
	if rec := h.request(t, http.MethodGet, "/api/users", "", secretaria); rec.Code != http.StatusForbidden {
		t.Fatalf("antes de conceder: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}

	grant := h.request(t, http.MethodPut, "/api/users/"+itoa(secretariaID)+"/overrides",
		`{"permission":"users.read","effect":"allow","reason":"cubrir vacaciones"}`, adminCookie)
	if grant.Code != http.StatusOK && grant.Code != http.StatusNoContent {
		t.Fatalf("conceder: código = %d (%s)", grant.Code, grant.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/users", "", secretaria); rec.Code != http.StatusOK {
		t.Fatalf("tras conceder: código = %d, se esperaba %d", rec.Code, http.StatusOK)
	}

	deny := h.request(t, http.MethodPut, "/api/users/"+itoa(secretariaID)+"/overrides",
		`{"permission":"users.read","effect":"deny","reason":"se revierte"}`, adminCookie)
	if deny.Code != http.StatusOK && deny.Code != http.StatusNoContent {
		t.Fatalf("denegar: código = %d (%s)", deny.Code, deny.Body.String())
	}
	if rec := h.request(t, http.MethodGet, "/api/users", "", secretaria); rec.Code != http.StatusForbidden {
		t.Fatalf("tras denegar: código = %d, se esperaba %d", rec.Code, http.StatusForbidden)
	}
}

func TestLogoutInvalidatesSession(t *testing.T) {
	h := newAPI(t)
	cookie, _ := h.setupSuperadmin(t)

	if rec := h.request(t, http.MethodPost, "/api/logout", "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: código = %d, se esperaba %d", rec.Code, http.StatusNoContent)
	}
	if rec := h.request(t, http.MethodGet, "/api/me", "", cookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("tras cerrar sesión: código = %d, se esperaba %d", rec.Code, http.StatusUnauthorized)
	}
}

// TestAdminActionsAuditedAndPasswordNeverLogged: las acciones del administrador
// quedan en la bitácora y la contraseña no aparece en ningún campo.
func TestAdminActionsAuditedAndPasswordNeverLogged(t *testing.T) {
	h := newAPI(t)
	adminCookie, adminID := h.setupSuperadmin(t)

	const password = "Clave-Unica-Irrepetible-77"
	create := h.request(t, http.MethodPost, "/api/users",
		`{"full_name":"Ana","username":"ana","password":"`+password+`"}`, adminCookie)
	if create.Code != http.StatusCreated {
		t.Fatalf("crear usuario: código = %d (%s)", create.Code, create.Body.String())
	}

	var rows *sql.Rows
	rows, err := h.db.QueryContext(context.Background(),
		"SELECT action, actor_id, entity_type, entity_id, IFNULL(before_hash,''), IFNULL(after_hash,''), IFNULL(details,'') FROM audit_log")
	if err != nil {
		t.Fatalf("no se pudo leer la bitácora: %v", err)
	}
	defer func() { _ = rows.Close() }()

	foundCreate := false
	for rows.Next() {
		var action, entityType, entityID, before, after, details string
		var actor sql.NullInt64
		if err := rows.Scan(&action, &actor, &entityType, &entityID, &before, &after, &details); err != nil {
			t.Fatalf("no se pudo leer una fila de auditoría: %v", err)
		}
		joined := action + entityType + entityID + before + after + details
		if strings.Contains(joined, password) {
			t.Fatalf("la bitácora contiene la contraseña en la fila %q", action)
		}
		if action == "user.create" && actor.Valid && actor.Int64 == adminID {
			foundCreate = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo recorrer la bitácora: %v", err)
	}
	if !foundCreate {
		t.Error("no se auditó la creación del usuario con el actor correcto")
	}
}

func TestDisableLastSuperadminFailsViaAPI(t *testing.T) {
	h := newAPI(t)
	cookie, id := h.setupSuperadmin(t)

	rec := h.request(t, http.MethodPost, "/api/users/"+itoa(id)+"/disable", "", cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d: se desactivó al último superadministrador", rec.Code, http.StatusConflict)
	}
}

// TestAuditLogIsImmutableEvenForSuperadmin refuerza la inmutabilidad desde el
// servidor: la base rechaza modificar o borrar la bitácora.
func TestAuditLogIsImmutableEvenForSuperadmin(t *testing.T) {
	h := newAPI(t)
	h.setupSuperadmin(t)

	if _, err := h.db.ExecContext(context.Background(), "UPDATE audit_log SET action = 'alterado'"); err == nil {
		t.Error("un superadministrador pudo modificar la bitácora")
	}
	if _, err := h.db.ExecContext(context.Background(), "DELETE FROM audit_log"); err == nil {
		t.Error("un superadministrador pudo borrar la bitácora")
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
