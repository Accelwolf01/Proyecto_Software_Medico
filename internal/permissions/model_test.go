package permissions_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// productSetup registra el catálogo de producto y los módulos sobre una base
// nueva, de modo que las pruebas de navegación, presets y roles ejerciten las
// claves reales del producto.
func productSetup(t *testing.T) (*permissions.Service, *sql.DB, *recordingAuditor) {
	t.Helper()
	registry := permissions.NewRegistry()
	if err := registry.RegisterAll(permissions.ProductModules(), permissions.ProductCapabilities()); err != nil {
		t.Fatalf("registrar el catálogo de producto: %v", err)
	}
	if err := registry.RegisterAll(permissions.Modules(), permissions.Capabilities()); err != nil {
		t.Fatalf("registrar las capacidades del módulo de permisos: %v", err)
	}
	// En producción el módulo de usuarios declara sus propias capacidades (vive
	// en el paquete auth, que importa a este). Se replican aquí para que el
	// preset de dueño incluya la administración de usuarios.
	if err := registry.RegisterAll(
		[]permissions.Module{{Key: permissions.ModuleUsers, Label: "Usuarios", NavPermission: "users.read"}},
		[]permissions.Definition{
			{Key: "users.read", Module: permissions.ModuleUsers, Description: "Ver usuarios"},
			{Key: "users.create", Module: permissions.ModuleUsers, Description: "Crear usuarios"},
			{Key: "users.update", Module: permissions.ModuleUsers, Description: "Editar usuarios"},
			{Key: "users.disable", Module: permissions.ModuleUsers, Description: "Activar o desactivar usuarios"},
		}); err != nil {
		t.Fatalf("registrar las capacidades de usuarios: %v", err)
	}
	db := newDB(t)
	rec := &recordingAuditor{}
	return permissions.NewService(db, registry, rec), db, rec
}

// TestNavigationListsOnlyModulesWithAGrantedPermission: el servidor devuelve
// únicamente los módulos cuyas capacidades posee el usuario. Sin la capacidad de
// un módulo, su pestaña no aparece.
func TestNavigationListsOnlyModulesWithAGrantedPermission(t *testing.T) {
	db := newDB(t)
	registry := permissions.NewRegistry()
	if err := registry.RegisterAll(
		[]permissions.Module{
			{Key: "users", Label: "Usuarios", NavPermission: "users.read"},
			{Key: "clinical", Label: "Historia clínica", NavPermission: "clinical.records.read"},
		},
		[]permissions.Definition{
			{Key: "users.read", Module: "users", Description: "Ver usuarios"},
			{Key: "clinical.records.read", Module: "clinical", Description: "Abrir historias clínicas"},
		}); err != nil {
		t.Fatalf("registrar: %v", err)
	}
	svc := permissions.NewService(db, registry, &recordingAuditor{})

	roleID := insertRole(t, db, "secretaria")
	grantRole(t, db, roleID, "users.read")
	userID := insertUser(t, db, roleID, false)

	modules, err := svc.Navigation(context.Background(), permissions.Principal{UserID: userID, RoleID: roleID})
	if err != nil {
		t.Fatalf("Navigation() devolvió error: %v", err)
	}
	if len(modules) != 1 || modules[0].Key != "users" {
		t.Fatalf("módulos = %+v, se esperaba únicamente users", modules)
	}
}

// TestNavigationRevealsModuleAfterGrant: conceder la capacidad de un módulo hace
// aparecer la pestaña; es el mecanismo del demostrable de la fase.
func TestNavigationRevealsModuleAfterGrant(t *testing.T) {
	svc, db, _ := productSetup(t)
	ctx := context.Background()
	actor := insertUser(t, db, 0, true)

	roleID := insertRole(t, db, "secretaria")
	userID := insertUser(t, db, roleID, false)
	principal := permissions.Principal{UserID: userID, RoleID: roleID}

	before, err := svc.Navigation(ctx, principal)
	if err != nil {
		t.Fatalf("Navigation() devolvió error: %v", err)
	}
	if containsModule(before, permissions.ModuleClinical) {
		t.Fatal("el módulo de historia clínica apareció sin la capacidad concedida")
	}

	if err := svc.SetOverride(ctx, actor, userID, permissions.PermClinicalRead, permissions.EffectAllow, "requiere apoyo clínico"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}

	after, err := svc.Navigation(ctx, principal)
	if err != nil {
		t.Fatalf("Navigation() devolvió error: %v", err)
	}
	if !containsModule(after, permissions.ModuleClinical) {
		t.Fatalf("el módulo de historia clínica no apareció tras conceder la capacidad: %+v", after)
	}
}

// TestPresetsIncludeTheThreeProductRoles: los presets son las tres plantillas del
// producto y la secretaría no puede abrir historias clínicas.
func TestPresetsIncludeTheThreeProductRoles(t *testing.T) {
	svc, _, _ := productSetup(t)
	presets := svc.Presets()

	if len(presets) < 3 {
		t.Fatalf("presets = %d, se esperaban al menos 3", len(presets))
	}
	byKey := map[string]permissions.Preset{}
	for _, p := range presets {
		byKey[p.Key] = p
	}
	for _, key := range []string{"owner", "professional", "secretary"} {
		if _, ok := byKey[key]; !ok {
			t.Errorf("falta el preset %q", key)
		}
	}
	if has(byKey["secretary"].Permissions, permissions.PermClinicalRead) {
		t.Error("el preset de secretaría no debe incluir la capacidad de abrir historias clínicas")
	}
	if !has(byKey["professional"].Permissions, permissions.PermClinicalRead) {
		t.Error("el preset de profesional debe incluir la capacidad de abrir historias clínicas")
	}
	if !has(byKey["owner"].Permissions, "users.read") {
		t.Error("el preset de dueño debe incluir la administración de usuarios")
	}
}

// TestCreateRoleFromPresetCopiesItsPermissions: partir de un preset y ajustar es
// el camino por defecto para crear un rol.
func TestCreateRoleFromPresetCopiesItsPermissions(t *testing.T) {
	svc, db, rec := productSetup(t)
	ctx := context.Background()
	actor := insertUser(t, db, 0, true)

	role, err := svc.CreateRole(ctx, actor, permissions.CreateRoleInput{
		Name:      "Secretaría del consultorio",
		PresetKey: "secretary",
	})
	if err != nil {
		t.Fatalf("CreateRole() devolvió error: %v", err)
	}
	if role.ID == 0 {
		t.Fatal("el rol creado no tiene identificador")
	}

	permissionsOfRole, err := svc.RolePermissions(ctx, role.ID)
	if err != nil {
		t.Fatalf("RolePermissions() devolvió error: %v", err)
	}
	if !has(permissionsOfRole, permissions.PermPatientsRead) {
		t.Errorf("el rol creado no heredó los permisos del preset: %v", permissionsOfRole)
	}
	if has(permissionsOfRole, permissions.PermClinicalRead) {
		t.Errorf("el rol creado heredó la capacidad que el preset no tiene: %v", permissionsOfRole)
	}
	if len(rec.entries) == 0 || rec.entries[len(rec.entries)-1].Action != "role.create" {
		t.Errorf("la creación del rol no quedó auditada: %+v", rec.entries)
	}
}

// TestCreateRoleRejectsUnknownPermission: no se puede conceder a un rol una
// capacidad que ningún módulo declaró.
func TestCreateRoleRejectsUnknownPermission(t *testing.T) {
	svc, db, _ := productSetup(t)
	actor := insertUser(t, db, 0, true)

	_, err := svc.CreateRole(context.Background(), actor, permissions.CreateRoleInput{
		Name:        "Roto",
		Permissions: []string{"permiso.inexistente"},
	})
	if err == nil {
		t.Fatal("CreateRole() aceptó una capacidad desconocida")
	}
}

// TestUpdateRoleReplacesPermissionsAndIsAudited: editar el rol reemplaza su
// conjunto de permisos y deja rastro.
func TestUpdateRoleReplacesPermissionsAndIsAudited(t *testing.T) {
	svc, db, rec := productSetup(t)
	ctx := context.Background()
	actor := insertUser(t, db, 0, true)

	role, err := svc.CreateRole(ctx, actor, permissions.CreateRoleInput{Name: "Enfermería", PresetKey: "secretary"})
	if err != nil {
		t.Fatalf("CreateRole() devolvió error: %v", err)
	}

	if _, err := svc.UpdateRole(ctx, actor, role.ID, permissions.UpdateRoleInput{
		Permissions: []string{permissions.PermPatientsRead},
	}); err != nil {
		t.Fatalf("UpdateRole() devolvió error: %v", err)
	}
	got, err := svc.RolePermissions(ctx, role.ID)
	if err != nil {
		t.Fatalf("RolePermissions() devolvió error: %v", err)
	}
	if len(got) != 1 || got[0] != permissions.PermPatientsRead {
		t.Fatalf("permisos del rol = %v, se esperaba únicamente patients.read", got)
	}
	if len(rec.entries) == 0 || rec.entries[len(rec.entries)-1].Action != "role.update" {
		t.Errorf("la edición del rol no quedó auditada: %+v", rec.entries)
	}
}

// TestEffectiveDetailedReportsOrigin: cada permiso efectivo informa de dónde
// viene: del rol, de una excepción o de ambos.
func TestEffectiveDetailedReportsOrigin(t *testing.T) {
	db := newDB(t)
	registry := permissions.NewRegistry()
	if err := registry.Register(
		permissions.Definition{Key: "users.read", Module: "users"},
		permissions.Definition{Key: "users.create", Module: "users"},
		permissions.Definition{Key: "users.disable", Module: "users"},
	); err != nil {
		t.Fatalf("registrar: %v", err)
	}
	svc := permissions.NewService(db, registry, &recordingAuditor{})

	roleID := insertRole(t, db, "secretaria")
	grantRole(t, db, roleID, "users.read")
	userID := insertUser(t, db, roleID, false)
	ctx := context.Background()

	// users.read ya lo concede el rol: la excepción deja el origen en "both".
	if err := svc.SetOverride(ctx, userID, userID, "users.read", permissions.EffectAllow, "refuerzo"); err != nil {
		t.Fatalf("SetOverride(allow) devolvió error: %v", err)
	}
	if err := svc.SetOverride(ctx, userID, userID, "users.create", permissions.EffectAllow, "cubre vacaciones"); err != nil {
		t.Fatalf("SetOverride(allow) devolvió error: %v", err)
	}
	if err := svc.SetOverride(ctx, userID, userID, "users.disable", permissions.EffectDeny, "sin acceso"); err != nil {
		t.Fatalf("SetOverride(deny) devolvió error: %v", err)
	}

	items, err := svc.EffectiveDetailed(ctx, permissions.Principal{UserID: userID, RoleID: roleID})
	if err != nil {
		t.Fatalf("EffectiveDetailed() devolvió error: %v", err)
	}
	byKey := map[string]permissions.EffectivePermission{}
	for _, it := range items {
		byKey[it.Key] = it
	}

	if got := byKey["users.read"]; got.Origin != permissions.OriginBoth || !got.Granted {
		t.Errorf("users.read = %+v, se esperaba origen %q concedido", got, permissions.OriginBoth)
	}
	if got := byKey["users.create"]; got.Origin != permissions.OriginOverride || !got.Granted {
		t.Errorf("users.create = %+v, se esperaba origen %q concedido", got, permissions.OriginOverride)
	}
	if got := byKey["users.disable"]; got.Origin != permissions.OriginOverride || got.Granted {
		t.Errorf("users.disable = %+v, se esperaba una denegación por excepción", got)
	}
}

// TestOverrideIssuesDetectRedundantAndContradictory: las excepciones que no
// cambian nada se marcan como redundantes y las que van contra el rol, como
// contradictorias.
func TestOverrideIssuesDetectRedundantAndContradictory(t *testing.T) {
	db := newDB(t)
	registry := permissions.NewRegistry()
	if err := registry.Register(
		permissions.Definition{Key: "users.read", Module: "users"},
		permissions.Definition{Key: "users.create", Module: "users"},
		permissions.Definition{Key: "users.disable", Module: "users"},
		permissions.Definition{Key: "audit.read", Module: "audit"},
	); err != nil {
		t.Fatalf("registrar: %v", err)
	}
	svc := permissions.NewService(db, registry, &recordingAuditor{})

	roleID := insertRole(t, db, "secretaria")
	grantRole(t, db, roleID, "users.read")
	grantRole(t, db, roleID, "users.create")
	userID := insertUser(t, db, roleID, false)
	ctx := context.Background()

	// Permitir lo que el rol ya concede: redundante.
	if err := svc.SetOverride(ctx, userID, userID, "users.read", permissions.EffectAllow, ""); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}
	// Denegar lo que el rol no concede: redundante.
	if err := svc.SetOverride(ctx, userID, userID, "users.disable", permissions.EffectDeny, ""); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}
	// Denegar lo que el rol concede: contradictoria.
	if err := svc.SetOverride(ctx, userID, userID, "users.create", permissions.EffectDeny, ""); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}
	// Permitir lo que el rol no concede: no es un problema.
	if err := svc.SetOverride(ctx, userID, userID, "audit.read", permissions.EffectAllow, "titular"); err != nil {
		t.Fatalf("SetOverride() devolvió error: %v", err)
	}

	issues, err := svc.OverrideIssues(ctx, userID, roleID)
	if err != nil {
		t.Fatalf("OverrideIssues() devolvió error: %v", err)
	}
	kind := map[string]string{}
	for _, it := range issues {
		kind[it.Permission] = it.Kind
	}
	if kind["users.read"] != permissions.IssueRedundant {
		t.Errorf("users.read = %q, se esperaba redundante", kind["users.read"])
	}
	if kind["users.disable"] != permissions.IssueRedundant {
		t.Errorf("users.disable = %q, se esperaba redundante", kind["users.disable"])
	}
	if kind["users.create"] != permissions.IssueContradictory {
		t.Errorf("users.create = %q, se esperaba contradictoria", kind["users.create"])
	}
	if _, ok := kind["audit.read"]; ok {
		t.Errorf("audit.read no debería reportarse como problema: %+v", issues)
	}
}

func has(list []string, key string) bool {
	for _, k := range list {
		if k == key {
			return true
		}
	}
	return false
}

func containsModule(modules []permissions.Module, key string) bool {
	for _, m := range modules {
		if m.Key == key {
			return true
		}
	}
	return false
}
