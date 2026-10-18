package permissions

// Claves de las capacidades que declara el propio modelo de permisos. Se usan
// como constantes para que el servidor y las pruebas no dependan de cadenas
// sueltas.
const (
	// PermManage permite conceder o revocar excepciones individuales.
	PermManage = "permissions.manage"
	// PermRolesRead permite ver el listado de roles.
	PermRolesRead = "roles.read"
)

// Capabilities declara las capacidades que expone el módulo de permisos. Se
// registran al arrancar, junto con las de los demás módulos.
func Capabilities() []Definition {
	return []Definition{
		{Key: PermManage, Module: "permissions", Description: "Conceder o revocar permisos individuales"},
		{Key: PermRolesRead, Module: "roles", Description: "Ver el listado de roles"},
	}
}
