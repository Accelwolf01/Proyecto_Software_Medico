// Package permissions implementa el modelo de permisos del sistema.
//
// Cada módulo declara al arrancar las capacidades que expone; un rol es una fila
// compuesta por esas capacidades y nunca una comparación de nombres en el
// código. El permiso efectivo de un usuario es la unión de lo que concede su rol
// con las excepciones individuales concedidas, menos las excepciones denegadas:
// la denegación explícita gana siempre. Si nada concede un permiso, se deniega.
package permissions

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Definition describe una capacidad declarada por un módulo. La clave es estable
// y viaja en las tablas de concesiones; el módulo agrupa capacidades para la
// interfaz, y la descripción se muestra en español.
type Definition struct {
	Key         string
	Module      string
	Description string
}

// Module describe un módulo de la aplicación. Agrupa capacidades para la
// interfaz y produce una pestaña de navegación. El servidor decide qué módulos
// ve un usuario según los permisos efectivos, de modo que agregar un módulo no
// obliga a tocar el código de permisos.
type Module struct {
	// Key es la clave estable del módulo, la misma que llevan sus capacidades.
	Key string
	// Label es el nombre que se muestra, en español.
	Label string
	// NavPermission es la capacidad que revela la pestaña. Si se deja vacía, el
	// módulo aparece cuando el usuario posee cualquier capacidad suya.
	NavPermission string
}

// Registry reúne las capacidades declaradas por los módulos al arrancar. Es
// seguro para uso concurrente, aunque en la práctica se llena una sola vez.
type Registry struct {
	mu       sync.RWMutex
	byKey    map[string]Definition
	order    []string
	modules  map[string]Module
	modOrder []string
}

// NewRegistry crea un registro vacío.
func NewRegistry() *Registry {
	return &Registry{byKey: make(map[string]Definition), modules: make(map[string]Module)}
}

// RegisterModules declara los módulos del sistema. Rechaza una clave vacía o
// repetida, para que dos módulos no se pisen en silencio.
func (r *Registry) RegisterModules(mods ...Module) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, mod := range mods {
		key := strings.TrimSpace(mod.Key)
		if key == "" {
			return fmt.Errorf("el registro de módulos recibió un módulo sin clave")
		}
		if _, exists := r.modules[key]; exists {
			return fmt.Errorf("el módulo %q ya estaba declarado", key)
		}
		mod.Key = key
		r.modules[key] = mod
		r.modOrder = append(r.modOrder, key)
	}
	return nil
}

// RegisterAll declara módulos y capacidades en una sola llamada, que es como los
// módulos se componen al arrancar.
func (r *Registry) RegisterAll(mods []Module, defs []Definition) error {
	if err := r.RegisterModules(mods...); err != nil {
		return err
	}
	return r.Register(defs...)
}

// Modules devuelve los módulos en el orden en que se declararon.
func (r *Registry) Modules() []Module {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Module, 0, len(r.modOrder))
	for _, key := range r.modOrder {
		out = append(out, r.modules[key])
	}
	return out
}

// ModuleExists informa si un módulo fue declarado.
func (r *Registry) ModuleExists(key string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.modules[key]
	return ok
}

// Register agrega definiciones. Rechaza una clave vacía o repetida para que dos
// módulos no se pisen en silencio.
func (r *Registry) Register(defs ...Definition) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, def := range defs {
		key := strings.TrimSpace(def.Key)
		if key == "" {
			return fmt.Errorf("el registro de permisos recibió una definición sin clave")
		}
		if _, exists := r.byKey[key]; exists {
			return fmt.Errorf("el permiso %q ya estaba declarado", key)
		}
		def.Key = key
		r.byKey[key] = def
		r.order = append(r.order, key)
	}
	return nil
}

// Has informa si una clave fue declarada.
func (r *Registry) Has(key string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.byKey[key]
	return ok
}

// All devuelve las definiciones en el orden en que se declararon.
func (r *Registry) All() []Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Definition, 0, len(r.order))
	for _, key := range r.order {
		out = append(out, r.byKey[key])
	}
	return out
}

// Keys devuelve las claves declaradas, ordenadas, útil para diagnóstico.
func (r *Registry) Keys() []string {
	keys := make([]string, 0, len(r.order))
	r.mu.RLock()
	for _, key := range r.order {
		keys = append(keys, key)
	}
	r.mu.RUnlock()
	sort.Strings(keys)
	return keys
}

// Effect es el sentido de una excepción individual.
type Effect string

const (
	// EffectAllow concede un permiso al margen del rol.
	EffectAllow Effect = "allow"
	// EffectDeny revoca un permiso aunque el rol lo conceda.
	EffectDeny Effect = "deny"
)

// Valid informa si el efecto es uno de los admitidos.
func (e Effect) Valid() bool {
	return e == EffectAllow || e == EffectDeny
}

// Principal es la identidad sobre la que se resuelven los permisos. No incluye
// datos de presentación: solo lo necesario para decidir.
type Principal struct {
	UserID       int64
	RoleID       int64
	IsSuperadmin bool
}

// Origen de un permiso efectivo. La interfaz de administración lo muestra para
// que el administrador entienda de dónde viene cada capacidad.
const (
	// OriginNone: nadie concede el permiso; está denegado por defecto.
	OriginNone = "none"
	// OriginRole: lo concede el rol del usuario.
	OriginRole = "role"
	// OriginOverride: lo concede o lo deniega una excepción individual.
	OriginOverride = "override"
	// OriginBoth: lo concede el rol y además una excepción individual.
	OriginBoth = "both"
	// OriginSuperadmin: lo concede implícitamente la bandera de superadministrador.
	OriginSuperadmin = "superadmin"
)

// EffectivePermission es el estado de una capacidad para un usuario, con su
// origen. La interfaz de administración lo usa para explicar cada permiso.
type EffectivePermission struct {
	Key      string
	Granted  bool
	FromRole bool
	// Override es la excepción vigente para esta capacidad, o cadena vacía si no
	// hay ninguna.
	Override Effect
	Origin   string
}

// Clasificación de una excepción individual frente al rol del usuario.
const (
	// IssueRedundant: la excepción no cambia el resultado respecto del rol.
	IssueRedundant = "redundant"
	// IssueContradictory: la excepción deniega un permiso que el rol concede.
	IssueContradictory = "contradictory"
)

// OverrideIssue señala una excepción que conviene revisar porque repite lo que
// hace el rol o va en contra de él.
type OverrideIssue struct {
	Permission string
	Effect     Effect
	Kind       string
	Message    string
}
