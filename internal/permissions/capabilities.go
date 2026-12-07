package permissions

// Claves de las capacidades que declara el propio modelo de permisos. Se usan
// como constantes para que el servidor y las pruebas no dependan de cadenas
// sueltas.
const (
	// PermManage permite conceder o revocar excepciones individuales de permiso.
	PermManage = "permissions.manage"
	// PermRolesRead permite ver el listado de roles.
	PermRolesRead = "roles.read"
	// PermRolesManage permite crear y editar roles.
	PermRolesManage = "roles.manage"
)

// Capabilities declara las capacidades que expone el módulo de permisos y roles.
// Se registran al arrancar, junto con las de los demás módulos.
func Capabilities() []Definition {
	return []Definition{
		{Key: PermManage, Module: ModuleRoles, Description: "Conceder o revocar permisos individuales"},
		{Key: PermRolesRead, Module: ModuleRoles, Description: "Ver los roles"},
		{Key: PermRolesManage, Module: ModuleRoles, Description: "Crear y editar roles"},
	}
}

// Modules declara los módulos que este paquete aporta a la navegación.
func Modules() []Module {
	return []Module{
		{Key: ModuleRoles, Label: "Roles y permisos", NavPermission: PermRolesRead},
	}
}
