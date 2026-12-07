// Package server expone el servidor HTTP del sistema de consultorios.
//
// El servidor es el único dueño de la base de datos: los clientes hablan por
// HTTP y nunca abren el archivo. Todas las rutas de la API pasan por un único
// punto de control que resuelve la sesión y, cuando la ruta lo exige, el permiso
// correspondiente. El modelo es de denegación por defecto: una ruta sin sesión
// válida y sin el permiso declarado no se ejecuta, y ningún manejador decide por
// su cuenta si el usuario puede o no.
//
// Mientras no exista ningún usuario, el servidor solo atiende el arranque
// inicial y las rutas públicas; cualquier otra petición se rechaza hasta que se
// cree el primer superadministrador.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/appointments"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/discovery"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/historycopy"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/versioncheck"
)

// sessionCookieName es el nombre de la cookie que lleva el testigo de sesión.
const sessionCookieName = "consultorios_session"

// Pinger comprueba que una dependencia crítica responde.
type Pinger interface {
	Ping(ctx context.Context) error
}

// DBPinger adapta *sql.DB a Pinger.
type DBPinger struct{ DB *sql.DB }

// Ping comprueba que la conexión con la base sigue viva.
func (p DBPinger) Ping(ctx context.Context) error { return p.DB.PingContext(ctx) }

// Options reúne las dependencias del servidor. Los servicios de autenticación,
// permisos y auditoría son opcionales: si faltan, solo se sirven la salud y el
// cascarón estático, lo que mantiene las pruebas de humo simples.
type Options struct {
	// DB es la dependencia cuya salud reporta /healthz.
	DB Pinger
	// Static es el contenido del cascarón web. Si es nil, no se sirve interfaz.
	Static fs.FS
	// Version se incluye en la respuesta del endpoint de salud.
	Version string
	// Users administra las cuentas.
	Users *auth.UserService
	// Sessions administra las sesiones.
	Sessions *auth.SessionService
	// Perms resuelve los permisos efectivos.
	Perms *permissions.Service
	// Auditor recibe los eventos de sesión y de administración.
	Auditor permissions.Auditor
	// AuditReader consulta la bitácora para las pantallas de auditoría.
	AuditReader *audit.Reader
	// SecureCookies activa el atributo Secure de la cookie de sesión.
	SecureCookies bool
	// Patients administra el padrón de pacientes.
	Patients *patients.Service
	// Fields administra el catálogo de campos configurables del consultorio.
	Fields *fields.Service
	// Catalog administra la parametrización que no es del paciente.
	Catalog *catalog.Service
	// Clinical administra la historia clínica y sus correcciones.
	Clinical *clinical.Service
	// Templates administra las plantillas de atención por especialidad.
	Templates *clinical.TemplateService
	// Attachments administra los adjuntos de la historia clínica.
	Attachments *clinical.AttachmentService
	// Appointments administra la agenda de citas.
	Appointments *appointments.Service
	// Documents administra los tipos de documento y sus plantillas.
	Documents *documents.Service
	// Issuing emite documentos, los numera y guarda su PDF congelado.
	Issuing *documents.IssuingService
	// Deliveries registra la entrega del aviso de privacidad con su constancia.
	Deliveries *documents.DeliveryService
	// HistoryDeliveries entrega una copia de la historia clínica con su constancia.
	HistoryDeliveries *historycopy.Service
	// Backup administra la creación, listado y restauración de respaldos.
	Backup *BackupService
	// Provision arma el sistema inicial: roles, cuentas genéricas y demo.
	Provision *provision.Service
	// Update informa si hay una versión más nueva publicada. Si es nil, el
	// aviso queda desactivado.
	Update *versioncheck.Checker
	// DataDir es la carpeta de datos del servidor. Se usa para entregar el
	// certificado de la CA a los puestos que se emparejan.
	DataDir string
	// ClientConfigDir es la carpeta donde el asistente guarda el emparejamiento
	// cuando este equipo se configura como puesto de trabajo.
	ClientConfigDir string
	// Discover busca servidores del consultorio en la red local. Si es nil se
	// usa el anuncio mDNS real; las pruebas inyectan uno propio.
	Discover func(ctx context.Context, timeoutSec int) ([]*discovery.ServerInfo, error)
}

// New construye el enrutador del servidor.
func New(opts Options) http.Handler {
	// Extraer *sql.DB del Pinger (que es un DBPinger) para uso directo en handlers.
	var db *sql.DB
	if pinger, ok := opts.DB.(DBPinger); ok {
		db = pinger.DB
	}

	s := &server{opts: opts, mux: http.NewServeMux(), db: db, pinFailures: map[int64]*pinFailure{}}

	// El arranque inicial depende de que no exista ningún usuario. Si la
	// consulta falla, se exige configurar: es más seguro pedir credenciales que
	// dejar la API abierta.
	if opts.Users != nil {
		count, err := opts.Users.Count(context.Background())
		s.setupRequired = err != nil || count == 0
	}

	s.routes()
	return s
}

type server struct {
	opts Options
	mux  *http.ServeMux
	db   *sql.DB // referencia directa para acceso a BD en handlers

	setupMu       sync.RWMutex
	setupRequired bool

	// El PIN es corto: se limita el número de intentos fallidos por sesión para
	// que probar combinaciones a mano no sea viable.
	pinMu       sync.Mutex
	pinFailures map[int64]*pinFailure
}

// pinFailure cuenta los intentos fallidos de una sesión y hasta cuándo vale ese
// conteo.
type pinFailure struct {
	count   int
	expires time.Time
}

const (
	pinMaxAttempts = 5
	pinBlockWindow = time.Minute
	pinIdleWindow  = 15 * time.Minute
)

// accessKind indica cómo trata el punto de control a una ruta.
type accessKind int

const (
	// accessSession exige una sesión válida, sin permiso concreto.
	accessSession accessKind = iota
	// accessPermission exige, además, un permiso concreto.
	accessPermission
)

// ServeHTTP aplica la barrera del arranque inicial y delega en el enrutador.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.isSetupRequired() && !setupExempt(r.URL.Path) {
		writeError(w, http.StatusConflict, "el sistema todavía no fue configurado: cree el primer superadministrador")
		return
	}
	s.mux.ServeHTTP(w, r)
}

// routes registra todas las rutas. Cada ruta protegida pasa por el mismo punto
// de control, de modo que no exista un camino que eluda la autorización.
func (s *server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	if s.opts.Static != nil {
		s.mux.Handle("GET /", http.FileServerFS(s.opts.Static))
	}

	if s.opts.Users == nil || s.opts.Sessions == nil || s.opts.Perms == nil {
		return
	}

	s.mux.HandleFunc("GET /api/setup/status", s.handleSetupStatus)
	s.mux.HandleFunc("GET /api/setup/ca", s.handleServerCA)
	s.mux.HandleFunc("POST /api/setup", s.handleSetup)
	s.mux.HandleFunc("POST /api/setup/pairing", s.handleSetupPairing)
	s.mux.HandleFunc("POST /api/setup/client/trust", s.handleClientTrustCA)
	s.mux.HandleFunc("GET /api/discovery/servers", s.handleDiscovery)
	s.mux.HandleFunc("POST /api/login", s.handleLogin)

	s.mux.HandleFunc("POST /api/logout", s.authGuard(accessSession, "", s.handleLogout))
	s.mux.HandleFunc("GET /api/me", s.authGuard(accessSession, "", s.handleMe))
	s.mux.HandleFunc("GET /api/system/update", s.authGuard(accessSession, "", s.handleUpdateStatus))
	s.mux.HandleFunc("PUT /api/me/password", s.authGuard(accessSession, "", s.handleChangeOwnPassword))
	s.mux.HandleFunc("GET /api/permissions", s.authGuard(accessSession, "", s.handleListPermissions))

	s.mux.HandleFunc("GET /api/roles", s.authGuard(accessPermission, permissions.PermRolesRead, s.handleListRoles))
	s.mux.HandleFunc("GET /api/role-presets", s.authGuard(accessPermission, permissions.PermRolesRead, s.handleListPresets))
	s.mux.HandleFunc("POST /api/roles", s.authGuard(accessPermission, permissions.PermRolesManage, s.handleCreateRole))
	s.mux.HandleFunc("GET /api/roles/{id}", s.authGuard(accessPermission, permissions.PermRolesRead, s.handleGetRole))
	s.mux.HandleFunc("PUT /api/roles/{id}", s.authGuard(accessPermission, permissions.PermRolesManage, s.handleUpdateRole))

	s.mux.HandleFunc("GET /api/users", s.authGuard(accessPermission, auth.PermUsersRead, s.handleListUsers))
	s.mux.HandleFunc("POST /api/users", s.authGuard(accessPermission, auth.PermUsersCreate, s.handleCreateUser))
	s.mux.HandleFunc("PATCH /api/users/{id}", s.authGuard(accessPermission, auth.PermUsersUpdate, s.handleUpdateUser))
	s.mux.HandleFunc("PUT /api/users/{id}/password", s.authGuard(accessPermission, auth.PermUsersUpdate, s.handleSetUserPassword))
	if s.opts.Catalog != nil {
		// Qué especialidades ejerce cada cuenta: se lee con el listado de
		// usuarios y se cambia con el permiso de edición, no con el de admin.
		s.mux.HandleFunc("GET /api/users/{id}/specialties", s.authGuard(accessPermission, auth.PermUsersRead, s.handleListUserSpecialties))
		s.mux.HandleFunc("PUT /api/users/{id}/specialties", s.authGuard(accessPermission, auth.PermUsersUpdate, s.handleSetUserSpecialties))
	}
	s.mux.HandleFunc("POST /api/users/{id}/disable", s.authGuard(accessPermission, auth.PermUsersDisable, s.handleDisableUser))
	s.mux.HandleFunc("POST /api/users/{id}/enable", s.authGuard(accessPermission, auth.PermUsersDisable, s.handleEnableUser))
	s.mux.HandleFunc("GET /api/users/{id}/effective", s.authGuard(accessPermission, permissions.PermManage, s.handleEffective))
	s.mux.HandleFunc("GET /api/users/{id}/overrides", s.authGuard(accessPermission, permissions.PermManage, s.handleListOverrides))
	s.mux.HandleFunc("PUT /api/users/{id}/overrides", s.authGuard(accessPermission, permissions.PermManage, s.handleSetOverride))
	s.mux.HandleFunc("DELETE /api/users/{id}/overrides/{permission}", s.authGuard(accessPermission, permissions.PermManage, s.handleDeleteOverride))

	// Puesto compartido: bloquear, desbloquear y cambiar de usuario con PIN.
	s.mux.HandleFunc("POST /api/session/lock", s.authGuard(accessSession, "", s.handleLock))
	s.mux.HandleFunc("POST /api/session/unlock", s.authGuard(accessSession, "", s.handleUnlock))
	s.mux.HandleFunc("GET /api/session/users", s.authGuard(accessSession, "", s.handlePINUsers))
	s.mux.HandleFunc("POST /api/session/switch", s.authGuard(accessSession, "", s.handleSwitch))
	s.mux.HandleFunc("PUT /api/me/pin", s.authGuard(accessSession, "", s.handleSetPIN))

	// Auditoría. Leer la bitácora y exportarla son capacidades distintas: quien
	// revisa no necesariamente puede sacar los datos del sistema.
	s.mux.HandleFunc("GET /api/audit", s.authGuard(accessPermission, permissions.PermAuditRead, s.handleAuditList))
	s.mux.HandleFunc("GET /api/audit/verify", s.authGuard(accessPermission, permissions.PermAuditRead, s.handleAuditVerify))
	s.mux.HandleFunc("GET /api/audit/export", s.authGuard(accessPermission, permissions.PermDataExport, s.handleAuditExport))
	s.mux.HandleFunc("GET /api/clinical/records/{patient}/access", s.authGuard(accessPermission, permissions.PermAuditPatientAccess, s.handlePatientAccess))

	s.registerPatients()
	s.registerCatalog()
	s.registerClinical()
	s.registerDocuments()
	s.registerAppointments()
	s.registerBackup()
	s.registerReports()
}

// registerReports registra los reportes operativos. Ver y exportar exigen
// reports.read: los archivos solo llevan conteos, no datos personales.
func (s *server) registerReports() {
	if s.db == nil {
		return
	}
	s.mux.HandleFunc("GET /api/reports/summary", s.authGuard(accessPermission, permissions.PermReportsRead, s.handleReportSummary))
	s.mux.HandleFunc("GET /api/reports/export", s.authGuard(accessPermission, permissions.PermReportsRead, s.handleReportExport))
}

// registerDocuments registra el catálogo de tipos, las plantillas versionadas y
// la emisión. Leer exige documents.read; administrar y publicar,
// documents.manage; emitir, documents.issue.
func (s *server) registerDocuments() {
	if s.opts.Documents == nil {
		return
	}
	mux := s.mux
	mux.HandleFunc("GET /api/document-types", s.authGuard(accessPermission, permDocumentsRead, s.handleListDocumentTypes))
	mux.HandleFunc("POST /api/document-types", s.authGuard(accessPermission, permDocumentsManage, s.handleCreateDocumentType))
	mux.HandleFunc("POST /api/document-types/{code}/enable", s.authGuard(accessPermission, permDocumentsManage, s.handleEnableDocumentType))
	mux.HandleFunc("POST /api/document-types/{code}/disable", s.authGuard(accessPermission, permDocumentsManage, s.handleDisableDocumentType))

	mux.HandleFunc("GET /api/document-templates", s.authGuard(accessPermission, permDocumentsRead, s.handleListDocumentTemplates))
	mux.HandleFunc("GET /api/document-templates/{code}", s.authGuard(accessPermission, permDocumentsRead, s.handleGetDocumentTemplate))
	mux.HandleFunc("POST /api/document-templates/{code}/versions", s.authGuard(accessPermission, permDocumentsManage, s.handlePublishDocumentTemplate))

	if s.opts.Issuing != nil {
		mux.HandleFunc("POST /api/documents", s.authGuard(accessPermission, permDocumentsIssue, s.handleIssueDocument))
		mux.HandleFunc("GET /api/documents", s.authGuard(accessPermission, permDocumentsRead, s.handleListIssuedDocuments))
		mux.HandleFunc("GET /api/documents/{id}", s.authGuard(accessPermission, permDocumentsRead, s.handleGetIssuedDocument))
		mux.HandleFunc("GET /api/documents/{id}/pdf", s.authGuard(accessPermission, permDocumentsRead, s.handleDownloadIssuedPDF))
	}

	// La entrega del aviso de privacidad (Ley 1581, art. 12) la registra quien
	// recibe al paciente; leer la constancia exige documents.read.
	if s.opts.Deliveries != nil {
		mux.HandleFunc("POST /api/patients/{id}/privacy-notice-deliveries", s.authGuard(accessPermission, permDocumentsDeliver, s.handleRecordPrivacyNoticeDelivery))
		mux.HandleFunc("GET /api/patients/{id}/privacy-notice-deliveries", s.authGuard(accessPermission, permDocumentsRead, s.handleListPrivacyNoticeDeliveries))
	}
}

// registerPatients registra las rutas del padrón de pacientes y de las
// autorizaciones. Cada ruta declara el permiso que exige.
func (s *server) registerPatients() {
	if s.opts.Patients == nil {
		return
	}
	mux := s.mux
	mux.HandleFunc("GET /api/patients", s.authGuard(accessPermission, permPatientsRead, s.handleListPatients))
	mux.HandleFunc("POST /api/patients", s.authGuard(accessPermission, permPatientsCreate, s.handleCreatePatient))
	mux.HandleFunc("POST /api/patients/import/preview", s.authGuard(accessPermission, permPatientsImport, s.handleImportPreview))
	mux.HandleFunc("POST /api/patients/import/confirm", s.authGuard(accessPermission, permPatientsImport, s.handleImportConfirm))
	mux.HandleFunc("GET /api/patients/{id}", s.authGuard(accessPermission, permPatientsRead, s.handleGetPatient))
	mux.HandleFunc("PUT /api/patients/{id}", s.authGuard(accessPermission, permPatientsUpdate, s.handleUpdatePatient))
	mux.HandleFunc("POST /api/patients/{id}/disable", s.authGuard(accessPermission, permPatientsUpdate, s.handleDisablePatient))
	mux.HandleFunc("POST /api/patients/{id}/enable", s.authGuard(accessPermission, permPatientsUpdate, s.handleEnablePatient))
	mux.HandleFunc("POST /api/patients/{id}/deceased", s.authGuard(accessPermission, permPatientsDeceased, s.handleMarkPatientDeceased))
	mux.HandleFunc("GET /api/patients/{id}/authorizations", s.authGuard(accessPermission, permPatientsRead, s.handleListAuthorizations))
	mux.HandleFunc("POST /api/patients/{id}/data-authorizations", s.authGuard(accessPermission, permPatientsDataAuth, s.handleRecordDataAuthorization))
	mux.HandleFunc("POST /api/patients/{id}/data-authorizations/{authID}/revoke", s.authGuard(accessPermission, permPatientsDataAuth, s.handleRevokeDataAuthorization))
	mux.HandleFunc("POST /api/patients/{id}/third-party-authorizations", s.authGuard(accessPermission, permPatientsThirdParty, s.handleRecordThirdPartyAuthorization))
	mux.HandleFunc("POST /api/patients/{id}/third-party-authorizations/{authID}/revoke", s.authGuard(accessPermission, permPatientsThirdParty, s.handleRevokeThirdPartyAuthorization))

	// Correcciones administrativas a solicitud del titular (Ley 1581, art. 24.3):
	// leer el historial exige patients.read; registrar la corrección, su propia
	// capacidad. Corrige la ficha, nunca el acto clínico.
	mux.HandleFunc("GET /api/patients/{id}/administrative-corrections", s.authGuard(accessPermission, permPatientsRead, s.handleListAdministrativeCorrections))
	mux.HandleFunc("POST /api/patients/{id}/administrative-corrections", s.authGuard(accessPermission, permPatientsAdministrativeCorrection, s.handleCorrectAdministrativeData))

	// Alergias y antecedentes: contenido clínico del paciente. Leer exige el
	// permiso clínico de lectura; registrar y resolver, el de escritura.
	mux.HandleFunc("GET /api/patients/{id}/allergies", s.authGuard(accessPermission, permClinicalRead, s.handleListAllergies))
	mux.HandleFunc("POST /api/patients/{id}/allergies", s.authGuard(accessPermission, permClinicalWrite, s.handleRecordAllergy))
	mux.HandleFunc("POST /api/patients/{id}/allergies/{allergyID}/resolve", s.authGuard(accessPermission, permClinicalWrite, s.handleResolveAllergy))
	mux.HandleFunc("GET /api/patients/{id}/history", s.authGuard(accessPermission, permClinicalRead, s.handleListHistory))
	mux.HandleFunc("POST /api/patients/{id}/history", s.authGuard(accessPermission, permClinicalWrite, s.handleRecordHistory))
	mux.HandleFunc("POST /api/patients/{id}/history/{historyID}/resolve", s.authGuard(accessPermission, permClinicalWrite, s.handleResolveHistory))

	// Odontograma (FDI). Leer exige clinical.read; registrar y resolver, clinical.write.
	mux.HandleFunc("GET /api/patients/{id}/teeth", s.authGuard(accessPermission, permClinicalRead, s.handleListTeeth))
	mux.HandleFunc("POST /api/patients/{id}/teeth", s.authGuard(accessPermission, permClinicalWrite, s.handleRecordTooth))
	mux.HandleFunc("POST /api/patients/{id}/teeth/{toothID}/resolve", s.authGuard(accessPermission, permClinicalWrite, s.handleResolveTooth))
	mux.HandleFunc("GET /api/patients/{id}/teeth/{toothID}/findings", s.authGuard(accessPermission, permClinicalRead, s.handleListToothFindings))
	mux.HandleFunc("POST /api/patients/{id}/teeth/{toothID}/findings", s.authGuard(accessPermission, permClinicalWrite, s.handleAddSurfaceFinding))
	mux.HandleFunc("POST /api/patients/{id}/teeth/findings/{findingID}/resolve", s.authGuard(accessPermission, permClinicalWrite, s.handleResolveSurfaceFinding))

	// Catálogo de procedimientos odontológicos. Leer exige clinical.read.
	mux.HandleFunc("GET /api/catalog/dental-procedures", s.authGuard(accessPermission, permClinicalRead, s.handleListDentalProcedures))
	mux.HandleFunc("GET /api/catalog/specialties/{code}/dental-procedure-template", s.authGuard(accessPermission, permClinicalRead, s.handleGetDentalProcedureTemplate))

	// Copia de la historia clínica (Ley 1581, art. 24.1). Entregarla exige la
	// capacidad de exportación; listar las constancias, la lectura clínica.
	if s.opts.HistoryDeliveries != nil {
		mux.HandleFunc("POST /api/patients/{id}/history-deliveries", s.authGuard(accessPermission, permClinicalExport, s.handleDeliverClinicalHistory))
		mux.HandleFunc("GET /api/patients/{id}/history-deliveries", s.authGuard(accessPermission, permClinicalRead, s.handleListHistoryDeliveries))
		mux.HandleFunc("GET /api/history-deliveries/{id}/file", s.authGuard(accessPermission, permClinicalExport, s.handleDownloadHistoryDelivery))
	}
}

// registerCatalog registra las rutas de parametrización: campos y
// especialidades.
func (s *server) registerCatalog() {
	if s.opts.Fields != nil {
		mux := s.mux
		mux.HandleFunc("GET /api/catalog/fields", s.authGuard(accessPermission, permCatalogRead, s.handleListFields))
		mux.HandleFunc("POST /api/catalog/fields", s.authGuard(accessPermission, permCatalogManage, s.handleCreateField))
		mux.HandleFunc("POST /api/catalog/fields/reorder", s.authGuard(accessPermission, permCatalogManage, s.handleReorderFields))
		mux.HandleFunc("PUT /api/catalog/fields/{id}", s.authGuard(accessPermission, permCatalogManage, s.handleUpdateField))
		mux.HandleFunc("POST /api/catalog/fields/{id}/disable", s.authGuard(accessPermission, permCatalogManage, s.handleDisableField))
		mux.HandleFunc("POST /api/catalog/fields/{id}/enable", s.authGuard(accessPermission, permCatalogManage, s.handleEnableField))
	}
	if s.opts.Catalog != nil {
		mux := s.mux
		// Listar especialidades es parte de escribir una atención: el profesional
		// elige la plantilla de su especialidad. Por eso se abre a quien pueda
		// leer la historia clínica; parametrizar sigue siendo del administrador.
		mux.HandleFunc("GET /api/catalog/specialties", s.authGuard(accessPermission, permClinicalRead, s.handleListSpecialties))
		mux.HandleFunc("POST /api/catalog/specialties", s.authGuard(accessPermission, permCatalogManage, s.handleCreateSpecialty))
		mux.HandleFunc("POST /api/catalog/specialties/{code}/enable", s.authGuard(accessPermission, permCatalogManage, s.handleEnableSpecialty))
		mux.HandleFunc("POST /api/catalog/specialties/{code}/disable", s.authGuard(accessPermission, permCatalogManage, s.handleDisableSpecialty))
	}
	if s.opts.Templates != nil {
		mux := s.mux
		mux.HandleFunc("GET /api/catalog/encounter-templates", s.authGuard(accessPermission, permCatalogRead, s.handleListEncounterTemplates))
		// La plantilla de la atención se lee con permiso clínico: es la que arma
		// el formulario con el que el profesional registra la consulta.
		mux.HandleFunc("GET /api/catalog/specialties/{code}/encounter-template", s.authGuard(accessPermission, permClinicalRead, s.handleGetEncounterTemplate))
		mux.HandleFunc("PUT /api/catalog/specialties/{code}/encounter-template", s.authGuard(accessPermission, permCatalogManage, s.handleSetEncounterTemplate))
	}
}

// registerAppointments registra la agenda. Leer exige appointments.read; crear,
// mover y cambiar el estado, appointments.manage.
func (s *server) registerAppointments() {
	if s.opts.Appointments == nil {
		return
	}
	mux := s.mux
	mux.HandleFunc("GET /api/appointments", s.authGuard(accessPermission, permAppointmentsRead, s.handleAgenda))
	mux.HandleFunc("GET /api/appointments/reasons", s.authGuard(accessPermission, permAppointmentsRead, s.handleAppointmentReasons))
	mux.HandleFunc("GET /api/appointments/professionals", s.authGuard(accessPermission, permAppointmentsRead, s.handleAppointmentProfessionals))
	mux.HandleFunc("GET /api/appointments/availability", s.authGuard(accessPermission, permAppointmentsRead, s.handleAvailability))
	mux.HandleFunc("POST /api/appointments/availability", s.authGuard(accessPermission, permAppointmentsAvailability, s.handleCreateAvailability))
	mux.HandleFunc("POST /api/appointments/availability/{id}/cancel", s.authGuard(accessPermission, permAppointmentsAvailability, s.handleCancelAvailability))
	mux.HandleFunc("GET /api/appointments/{id}", s.authGuard(accessPermission, permAppointmentsRead, s.handleGetAppointment))
	mux.HandleFunc("POST /api/appointments", s.authGuard(accessPermission, permAppointmentsManage, s.handleCreateAppointment))
	mux.HandleFunc("POST /api/appointments/{id}/reschedule", s.authGuard(accessPermission, permAppointmentsManage, s.handleRescheduleAppointment))
	mux.HandleFunc("POST /api/appointments/{id}/cancel", s.authGuard(accessPermission, permAppointmentsManage, s.handleCancelAppointment))
	mux.HandleFunc("POST /api/appointments/{id}/no-show", s.authGuard(accessPermission, permAppointmentsManage, s.handleNoShowAppointment))
	mux.HandleFunc("POST /api/appointments/{id}/arrive", s.authGuard(accessPermission, permAppointmentsManage, s.handleArriveAppointment))
	mux.HandleFunc("POST /api/appointments/{id}/link-encounter", s.authGuard(accessPermission, permAppointmentsManage, s.handleLinkAppointmentEncounter))
}

// registerBackup registra las rutas de respaldo y restauración.
// Leer la lista exige backup.run; crear y restaurar también.
func (s *server) registerBackup() {
	if s.opts.Backup == nil {
		return
	}
	mux := s.mux
	mux.HandleFunc("POST /api/backup", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleCreateBackup))
	mux.HandleFunc("GET /api/backups", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleListBackups))
	mux.HandleFunc("POST /api/restore", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleRestore))

	// Copia externa automática (T8.7).
	mux.HandleFunc("GET /api/backup/external-config", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleGetExternalCopyConfig))
	mux.HandleFunc("PUT /api/backup/external-config", s.authGuard(accessPermission, permissions.PermDataExport, s.handleSetExternalCopyConfig))
	mux.HandleFunc("GET /api/backup/external-status", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleGetExternalCopyStatus))

	// Estimación de crecimiento y avisos de almacenamiento (T8.8).
	mux.HandleFunc("GET /api/backup/storage-estimate", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleGetStorageEstimate))

	// Prueba periódica de restauración (T8.6).
	// Ver el estado: cualquier usuario con backup.run (para que el dueño lo vea en su dashboard).
	mux.HandleFunc("GET /api/backup/restore-test", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleGetRestoreTest))
	// Registrar prueba: solo admin (permiso de gestión de datos).
	mux.HandleFunc("POST /api/backup/restore-test", s.authGuard(accessPermission, permissions.PermDataExport, s.handleRecordRestoreTest))
	// Verificar integridad de un respaldo específico.
	mux.HandleFunc("GET /api/backups/{id}/verify", s.authGuard(accessPermission, permissions.PermBackupRun, s.handleVerifyBackupOnly))
}

// authGuard es el único punto de control de autorización. Resuelve la sesión,
// carga el usuario y, cuando la ruta exige un permiso, lo comprueba. Si algo
// falta, la petición se rechaza antes de llegar al manejador.
func (s *server) authGuard(kind accessKind, permission string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "se requiere iniciar sesión")
			return
		}
		session, err := s.opts.Sessions.Lookup(r.Context(), cookie.Value)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "la sesión no es válida o venció")
			return
		}
		user, err := s.opts.Users.ByID(r.Context(), session.UserID)
		if err != nil || user.Disabled() {
			writeError(w, http.StatusUnauthorized, "la sesión no es válida")
			return
		}

		// Una sesión bloqueada solo alcanza las rutas del propio bloqueo y la
		// identidad: con ella no se opera ni se consultan datos.
		if session.Locked() && !allowedWhileLocked(r.URL.Path) {
			writeError(w, http.StatusLocked, "la sesión está bloqueada")
			return
		}

		principal := permissions.Principal{UserID: user.ID, RoleID: user.RoleID, IsSuperadmin: user.IsSuperadmin}

		if kind == accessPermission {
			ok, err := s.opts.Perms.Has(r.Context(), principal, permission)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "no se pudo resolver el permiso")
				return
			}
			if !ok {
				writeError(w, http.StatusForbidden, "no tiene permiso para esta operación")
				return
			}
		}

		ctx := context.WithValue(r.Context(), requestKey{}, requestContext{user: user, principal: principal, session: session})
		h(w, r.WithContext(ctx))
	}
}

// requestKey es la clave con la que viaja el contexto de la petición.
type requestKey struct{}

// requestContext reúne lo resuelto por el punto de control para los manejadores.
type requestContext struct {
	user      auth.User
	principal permissions.Principal
	session   auth.Session
}

func currentRequest(r *http.Request) requestContext {
	rc, _ := r.Context().Value(requestKey{}).(requestContext)
	return rc
}

// allowedWhileLocked indica las rutas que siguen disponibles con la sesión
// bloqueada: consultar la identidad, cerrar sesión y desbloquear o cambiar de
// usuario. Todo lo demás responde 423.
func allowedWhileLocked(path string) bool {
	if path == "/api/me" || path == "/api/logout" {
		return true
	}
	return strings.HasPrefix(path, "/api/session/")
}

// isSetupRequired informa si todavía falta el arranque inicial.
func (s *server) isSetupRequired() bool {
	s.setupMu.RLock()
	defer s.setupMu.RUnlock()
	return s.setupRequired
}

// setSetupComplete marca el arranque inicial como concluido.
func (s *server) setSetupComplete() {
	s.setupMu.Lock()
	s.setupRequired = false
	s.setupMu.Unlock()
}

// setupExempt indica las rutas que sí se atienden antes del arranque inicial:
// la salud, lo estático y las propias del arranque.
//
// El certificado de la CA y el descubrimiento también pasan: un puesto que se
// suma al consultorio los necesita antes de tener cuenta, y ninguno de los dos
// expone datos clínicos (el certificado es público y el descubrimiento solo
// repite lo que ya se anuncia en la red).
func setupExempt(path string) bool {
	switch path {
	case "/api/setup",
		"/api/setup/status",
		"/api/setup/pairing",
		"/api/setup/ca",
		"/api/setup/client/trust",
		"/api/discovery/servers":
		return true
	}
	return !strings.HasPrefix(path, "/api/")
}

// healthResponse es el cuerpo del endpoint de salud.
type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unhealthy", Error: "sin base de datos"})
		return
	}
	if err := s.opts.DB.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unhealthy", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok", Version: s.opts.Version})
}

// --- Infraestructura de respuestas ---

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("no se pudo escribir la respuesta JSON: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// decodeJSON lee el cuerpo JSON de la petición con un tope de tamaño.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "el cuerpo de la petición no es válido")
		return false
	}
	return true
}

func (s *server) sessionCookie(token string) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.opts.SecureCookies,
	}
}

func (s *server) clearSessionCookie() *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.opts.SecureCookies,
		MaxAge:   -1,
	}
}

// writeServiceError traduce los errores de dominio a códigos HTTP.
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "usuario o contraseña incorrectos")
	case errors.Is(err, auth.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "el usuario no existe")
	case errors.Is(err, auth.ErrUsernameTaken):
		writeError(w, http.StatusConflict, "el nombre de usuario ya está en uso")
	case errors.Is(err, auth.ErrLastSuperadmin):
		writeError(w, http.StatusConflict, "no se puede dejar al sistema sin ningún superadministrador activo")
	case errors.Is(err, auth.ErrInvalidInput):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, permissions.ErrUnknownPermission):
		writeError(w, http.StatusUnprocessableEntity, "el permiso indicado no existe")
	case errors.Is(err, permissions.ErrUnknownPreset):
		writeError(w, http.StatusUnprocessableEntity, "la plantilla de rol indicada no existe")
	case errors.Is(err, permissions.ErrRoleNameTaken):
		writeError(w, http.StatusConflict, "el nombre del rol ya está en uso")
	case errors.Is(err, permissions.ErrRoleNotFound):
		writeError(w, http.StatusNotFound, "el rol no existe")
	case errors.Is(err, permissions.ErrInvalidRole):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, permissions.ErrNoOverride):
		writeError(w, http.StatusNotFound, "no hay una excepción para ese permiso")
	case errors.Is(err, patients.ErrPatientNotFound):
		writeError(w, http.StatusNotFound, "el paciente no existe")
	case errors.Is(err, patients.ErrDocumentTaken):
		writeError(w, http.StatusConflict, "ya existe un paciente con ese documento")
	case errors.Is(err, patients.ErrInvalidPatient):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, patients.ErrAlreadyDeceased):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, patients.ErrInvalidCorrection):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, patients.ErrNoCorrection):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, patients.ErrAuthorizationNotFound):
		writeError(w, http.StatusNotFound, "la autorización no existe")
	case errors.Is(err, patients.ErrAlreadyRevoked):
		writeError(w, http.StatusConflict, "la autorización ya estaba revocada")
	case errors.Is(err, patients.ErrInvalidAuthorization):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, patients.ErrAllergyNotFound):
		writeError(w, http.StatusNotFound, "la alergia no existe")
	case errors.Is(err, patients.ErrInvalidAllergy):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, patients.ErrAlreadyResolved):
		writeError(w, http.StatusConflict, "la alergia ya estaba resuelta")
	case errors.Is(err, patients.ErrHistoryNotFound):
		writeError(w, http.StatusNotFound, "el antecedente no existe")
	case errors.Is(err, patients.ErrInvalidHistory):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, patients.ErrHistoryAlreadyResolved):
		writeError(w, http.StatusConflict, "el antecedente ya estaba resuelto")
	case errors.Is(err, fields.ErrFieldNotFound):
		writeError(w, http.StatusNotFound, "el campo no existe")
	case errors.Is(err, fields.ErrFieldKeyTaken):
		writeError(w, http.StatusConflict, "ya existe un campo con esa clave")
	case errors.Is(err, fields.ErrKeyReserved):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, fields.ErrInvalidField):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, catalog.ErrSpecialtyNotFound):
		writeError(w, http.StatusNotFound, "la especialidad no existe")
	case errors.Is(err, catalog.ErrSpecialtyExists):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, catalog.ErrInvalidSpecialty):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, clinical.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "el registro clínico no existe")
	case errors.Is(err, clinical.ErrInvalidRecord):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, clinical.ErrTemplateNotFound):
		writeError(w, http.StatusNotFound, "la plantilla de la especialidad no existe")
	case errors.Is(err, clinical.ErrInvalidTemplate):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, clinical.ErrAttachmentNotFound):
		writeError(w, http.StatusNotFound, "el adjunto no existe")
	case errors.Is(err, clinical.ErrUnknownRecord):
		writeError(w, http.StatusNotFound, "el registro clínico no existe")
	case errors.Is(err, clinical.ErrAttachmentTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "el adjunto supera el tamaño máximo permitido")
	case errors.Is(err, clinical.ErrEmptyAttachment):
		writeError(w, http.StatusUnprocessableEntity, "el adjunto está vacío")
	case errors.Is(err, clinical.ErrInvalidAttachment):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, clinical.ErrNotDraft), errors.Is(err, clinical.ErrAlreadySigned), errors.Is(err, clinical.ErrOriginalNotSigned):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, documents.ErrTypeNotFound):
		writeError(w, http.StatusNotFound, "el tipo de documento no existe")
	case errors.Is(err, documents.ErrTypeCodeTaken):
		writeError(w, http.StatusConflict, "ya existe un tipo de documento con ese código")
	case errors.Is(err, documents.ErrInvalidType):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, documents.ErrTemplateNotFound):
		writeError(w, http.StatusNotFound, "la plantilla del documento no existe")
	case errors.Is(err, documents.ErrInvalidTemplate):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, documents.ErrDocumentTypeDisabled):
		writeError(w, http.StatusConflict, "el tipo de documento está desactivado")
	case errors.Is(err, documents.ErrPatientNotFound):
		writeError(w, http.StatusNotFound, "el paciente no existe")
	case errors.Is(err, documents.ErrPatientRequired):
		writeError(w, http.StatusUnprocessableEntity, "el tipo de documento exige un paciente")
	case errors.Is(err, documents.ErrMissingValues), errors.Is(err, documents.ErrInvalidDocument):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, documents.ErrDocumentNotFound):
		writeError(w, http.StatusNotFound, "el documento emitido no existe")
	case errors.Is(err, documents.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "la atención no existe")
	case errors.Is(err, documents.ErrDocumentFile):
		writeError(w, http.StatusInternalServerError, "el archivo del documento no coincide con su huella")
	case errors.Is(err, documents.ErrInvalidDelivery):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, documents.ErrPrivacyNoticeNotPublished):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, historycopy.ErrInvalidInput):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, historycopy.ErrNoHistory):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, historycopy.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, historycopy.ErrNotFound):
		writeError(w, http.StatusNotFound, "la entrega de la copia no existe")
	case errors.Is(err, historycopy.ErrFileMismatch):
		writeError(w, http.StatusInternalServerError, "el archivo de la copia no coincide con su huella")
	case errors.Is(err, appointments.ErrAppointmentNotFound):
		writeError(w, http.StatusNotFound, "la cita no existe")
	case errors.Is(err, appointments.ErrAvailabilityNotFound):
		writeError(w, http.StatusNotFound, "el bloque de disponibilidad no existe")
	case errors.Is(err, appointments.ErrAppointmentConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, appointments.ErrNotScheduled), errors.Is(err, appointments.ErrAlreadyLinked):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, appointments.ErrNoAvailability), errors.Is(err, appointments.ErrAvailabilityConflict),
		errors.Is(err, appointments.ErrAvailabilityInUse), errors.Is(err, appointments.ErrAvailabilityClosed):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, appointments.ErrAvailabilityForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, appointments.ErrInvalidAppointment), errors.Is(err, appointments.ErrInvalidReason),
		errors.Is(err, appointments.ErrInvalidAvailability):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "no se pudo completar la operación")
	}
}

// auditEvent registra un evento con la marca de tiempo del servidor.
func (s *server) auditEvent(r *http.Request, actorID int64, action, entityType, entityID, details string) {
	if s.opts.Auditor == nil {
		return
	}
	_ = s.opts.Auditor.Record(r.Context(), audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Details:    details,
	})
}

// odontologiaHabilitada verifica si la especialidad de odontología está activa.
func (s *server) odontologiaHabilitada(ctx context.Context) bool {
	if s.opts.Catalog == nil {
		return false
	}
	sp, err := s.opts.Catalog.List(ctx)
	if err != nil {
		return false
	}
	for _, s := range sp {
		if s.Code == "dentistry" && s.Enabled {
			return true
		}
	}
	return false
}
