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

// Registry reúne las capacidades declaradas por los módulos al arrancar. Es
// seguro para uso concurrente, aunque en la práctica se llena una sola vez.
type Registry struct {
	mu    sync.RWMutex
	byKey map[string]Definition
	order []string
}

// NewRegistry crea un registro vacío.
func NewRegistry() *Registry {
	return &Registry{byKey: make(map[string]Definition)}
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
