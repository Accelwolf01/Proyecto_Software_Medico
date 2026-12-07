package provision_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

type provisionHarness struct {
	ctx      context.Context
	db       *sql.DB
	svc      *provision.Service
	catalog  *catalog.Service
	clinical *clinical.Service
	actorID  int64
}

func newProvisionHarness(t *testing.T) provisionHarness {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "provision.db"))
	if err != nil {
		t.Fatalf("abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("aplicar migraciones: %v", err)
	}

	registry := permissions.NewRegistry()
	if err := registry.RegisterModules(permissions.ProductModules()...); err != nil {
		t.Fatalf("registrar módulos de producto: %v", err)
	}
	if err := registry.RegisterModules(permissions.Modules()...); err != nil {
		t.Fatalf("registrar módulos: %v", err)
	}
	if err := registry.RegisterModules(auth.Modules()...); err != nil {
		t.Fatalf("registrar módulos de auth: %v", err)
	}
	if err := registry.Register(permissions.ProductCapabilities()...); err != nil {
		t.Fatalf("registrar capacidades de producto: %v", err)
	}
	if err := registry.Register(auth.Capabilities()...); err != nil {
		t.Fatalf("registrar capacidades de auth: %v", err)
	}
	if err := registry.Register(permissions.Capabilities()...); err != nil {
		t.Fatalf("registrar capacidades: %v", err)
	}

	writer := audit.NewWriter(db)
	userSvc := auth.NewUserService(db, writer)
	permSvc := permissions.NewService(db, registry, writer)
	fieldSvc := fields.NewService(db, writer)
	catalogSvc := catalog.NewService(db, writer)
	patientSvc := patients.NewService(db, fieldSvc, writer)
	clinicalSvc := clinical.NewService(db, writer)
	documentSvc := documents.NewService(db, writer)

	actor, err := userSvc.Create(ctx, 0, auth.CreateUserInput{
		Username:     "admin",
		FullName:     "Administrador",
		Password:     "Clave-Segura-1",
		IsSuperadmin: true,
	})
	if err != nil {
		t.Fatalf("crear el administrador: %v", err)
	}

	return provisionHarness{
		ctx:      ctx,
		db:       db,
		svc:      provision.NewService(db, userSvc, permSvc, catalogSvc, patientSvc, clinicalSvc, documentSvc),
		catalog:  catalogSvc,
		clinical: clinicalSvc,
		actorID:  actor.ID,
	}
}

// TestEnsureStructureCreatesRolesAndAccounts: el sistema inicial trae los roles
// de trabajo, las dos cuentas genéricas y el médico ejerciendo una especialidad.
func TestEnsureStructureCreatesRolesAndAccounts(t *testing.T) {
	h := newProvisionHarness(t)

	structure, err := h.svc.EnsureStructure(h.ctx, h.actorID, "medicine")
	if err != nil {
		t.Fatalf("armar la estructura: %v", err)
	}
	if len(structure.Accounts) != 2 {
		t.Fatalf("cuentas = %d, se esperaban 2", len(structure.Accounts))
	}
	for _, account := range structure.Accounts {
		if !account.Created {
			t.Errorf("la cuenta %q debía crearse ahora", account.Username)
		}
		if len(account.Password) != 8 {
			t.Errorf("la contraseña de %q mide %d, se esperaban 8 (12345678)", account.Username, len(account.Password))
		}
		if account.Password != "12345678" {
			t.Errorf("la contraseña de %q = %q, se esperaba 12345678", account.Username, account.Password)
		}
	}

	codes, err := h.catalog.SpecialtiesForUser(h.ctx, structure.DoctorID)
	if err != nil {
		t.Fatalf("leer especialidades del médico: %v", err)
	}
	if len(codes) != 1 || codes[0] != "medicine" {
		t.Errorf("especialidades del médico = %v, se esperaba [medicine]", codes)
	}

	var roles int
	if err := h.db.QueryRowContext(h.ctx,
		"SELECT COUNT(*) FROM roles WHERE name IN ('Médico', 'Secretaría')").Scan(&roles); err != nil {
		t.Fatalf("contar roles: %v", err)
	}
	if roles != 2 {
		t.Errorf("roles de trabajo = %d, se esperaban 2", roles)
	}
}

// TestEnsureStructureIsIdempotent: repetir el arranque no duplica roles ni
// cuentas, y no vuelve a mostrar contraseñas que ya se entregaron.
func TestEnsureStructureIsIdempotent(t *testing.T) {
	h := newProvisionHarness(t)

	first, err := h.svc.EnsureStructure(h.ctx, h.actorID, "medicine")
	if err != nil {
		t.Fatalf("primer arranque: %v", err)
	}
	second, err := h.svc.EnsureStructure(h.ctx, h.actorID, "medicine")
	if err != nil {
		t.Fatalf("segundo arranque: %v", err)
	}
	if second.DoctorID != first.DoctorID {
		t.Errorf("el médico cambió de id: %d -> %d", first.DoctorID, second.DoctorID)
	}
	for _, account := range second.Accounts {
		if account.Created {
			t.Errorf("la cuenta %q se volvió a crear", account.Username)
		}
		if account.Password != "" {
			t.Errorf("la cuenta %q volvió a exponer una contraseña", account.Username)
		}
	}

	var users, roles int
	_ = h.db.QueryRowContext(h.ctx, "SELECT COUNT(*) FROM users").Scan(&users)
	_ = h.db.QueryRowContext(h.ctx, "SELECT COUNT(*) FROM roles").Scan(&roles)
	if users != 3 {
		t.Errorf("usuarios = %d, se esperaban 3 (admin, médico y secretaría)", users)
	}
	if roles != 2 {
		t.Errorf("roles = %d, se esperaban 2", roles)
	}
}

// TestSeedDemoCreatesSignedHistories: los cinco pacientes llegan con una
// atención firmada, y la cadena de integridad clínica sigue siendo válida.
func TestSeedDemoCreatesSignedHistories(t *testing.T) {
	h := newProvisionHarness(t)
	if _, err := h.svc.EnsureStructure(h.ctx, h.actorID, "medicine"); err != nil {
		t.Fatalf("armar la estructura: %v", err)
	}

	cargados, err := h.svc.SeedDemo(h.ctx, h.actorID)
	if err != nil {
		t.Fatalf("cargar la demostración: %v", err)
	}
	if cargados != 5 {
		t.Fatalf("pacientes cargados = %d, se esperaban 5", cargados)
	}

	var pacientes, firmadas int
	_ = h.db.QueryRowContext(h.ctx,
		"SELECT COUNT(*) FROM patients WHERE document_type = 'DEMO'").Scan(&pacientes)
	_ = h.db.QueryRowContext(h.ctx,
		"SELECT COUNT(*) FROM clinical_records WHERE signed_at IS NOT NULL").Scan(&firmadas)
	if pacientes != 5 {
		t.Errorf("pacientes DEMO = %d, se esperaban 5", pacientes)
	}
	if firmadas != 5 {
		t.Errorf("atenciones firmadas = %d, se esperaban 5", firmadas)
	}

	verificadas, err := h.clinical.VerifyAllIntegrity(h.ctx)
	if err != nil {
		t.Fatalf("verificar la cadena clínica: %v", err)
	}
	if verificadas != 5 {
		t.Errorf("registros verificados = %d, se esperaban 5", verificadas)
	}

	// Una segunda pasada no agrega nada.
	if otraVez, err := h.svc.SeedDemo(h.ctx, h.actorID); err != nil || otraVez != 0 {
		t.Fatalf("segunda carga = %d (%v), se esperaba 0 sin error", otraVez, err)
	}
}
