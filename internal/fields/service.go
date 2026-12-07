// Package fields administra el catálogo de campos configurables de la ficha
// administrativa del paciente.
//
// Las definiciones viven en datos, no en código: un consultorio agrega un campo
// como "segundo teléfono" sin recompilar. Los valores de esos campos se guardan
// en la columna JSON de la ficha del paciente; este paquete solo administra las
// definiciones y codifica y decodifica esos valores.
//
// Deshabilitar un campo nunca lo elimina: deja de ofrecerse y conserva su
// definición, de modo que los valores ya cargados siguen siendo legibles.
package fields

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores del catálogo de campos.
var (
	// ErrFieldNotFound indica que no existe un campo con ese identificador.
	ErrFieldNotFound = errors.New("el campo no existe")
	// ErrFieldKeyTaken indica que ya existe un campo con esa clave.
	ErrFieldKeyTaken = errors.New("ya existe un campo con esa clave")
	// ErrInvalidField indica datos de campo inválidos.
	ErrInvalidField = errors.New("datos de campo inválidos")
	// ErrKeyReserved indica que la clave elegida choca con un dato estándar de
	// la ficha del paciente.
	ErrKeyReserved = errors.New("la clave del campo está reservada por la ficha del paciente")
)

// keyPattern exige una clave en minúsculas, con dígitos y guion bajo: es la
// llave que viaja dentro del JSON de valores, así que conviene que sea estable y
// legible.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// reservedKeys son las claves que ya ocupan un dato estándar de la ficha. No se
// pueden usar como campo configurable porque colisionarían dentro del objeto de
// valores.
var reservedKeys = map[string]bool{
	"id": true, "full_name": true, "document_type": true, "document_number": true,
	"birth_date": true, "phone": true, "address": true, "email": true,
	"emergency_contact_name": true, "emergency_contact_phone": true, "field_values": true,
}

// FieldType es el tipo de un campo configurable. Define cómo se muestra y qué se
// espera de su valor.
type FieldType string

const (
	// TypeText es una línea de texto.
	TypeText FieldType = "text"
	// TypeTextarea es un texto de varias líneas.
	TypeTextarea FieldType = "textarea"
	// TypeNumber es un número.
	TypeNumber FieldType = "number"
	// TypeDate es una fecha.
	TypeDate FieldType = "date"
	// TypeSelect es una lista cerrada de opciones.
	TypeSelect FieldType = "select"
	// TypePhone es un teléfono.
	TypePhone FieldType = "phone"
	// TypeEmail es un correo electrónico.
	TypeEmail FieldType = "email"
)

// Valid informa si el tipo es uno de los admitidos.
func (t FieldType) Valid() bool {
	switch t {
	case TypeText, TypeTextarea, TypeNumber, TypeDate, TypeSelect, TypePhone, TypeEmail:
		return true
	}
	return false
}

// FieldDef es una definición de campo configurable.
type FieldDef struct {
	ID       int64
	Key      string
	Label    string
	Type     FieldType
	Options  []string
	Position int
	Required bool
	// DisabledAt en cero significa habilitado.
	DisabledAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Disabled informa si el campo está deshabilitado.
func (f FieldDef) Disabled() bool { return !f.DisabledAt.IsZero() }

// CreateInput reúne los datos para crear un campo.
type CreateInput struct {
	Key      string
	Label    string
	Type     FieldType
	Options  []string
	Required bool
}

// UpdateInput permite cambiar campos concretos. Un campo nil no se modifica.
type UpdateInput struct {
	Label    *string
	Options  *[]string
	Required *bool
}

// Service administra el catálogo de campos.
type Service struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewService construye el servicio sobre la base indicada.
func NewService(db *sql.DB, auditor permissions.Auditor) *Service {
	return &Service{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const selectColumns = `id, key, label, field_type, options, position, required, disabled_at, created_at, updated_at`

// List devuelve todas las definiciones, habilitadas y deshabilitadas, en el
// orden de presentación.
func (s *Service) List(ctx context.Context) ([]FieldDef, error) {
	return s.query(ctx, "SELECT "+selectColumns+" FROM field_defs ORDER BY position, id")
}

// Active devuelve solo los campos habilitados, en el orden de presentación. Es lo
// que se ofrece al cargar la ficha de un paciente.
func (s *Service) Active(ctx context.Context) ([]FieldDef, error) {
	return s.query(ctx, "SELECT "+selectColumns+" FROM field_defs WHERE disabled_at IS NULL ORDER BY position, id")
}

// ByID busca una definición por su identificador.
func (s *Service) ByID(ctx context.Context, id int64) (FieldDef, error) {
	rows, err := s.query(ctx, "SELECT "+selectColumns+" FROM field_defs WHERE id = ?", id)
	if err != nil {
		return FieldDef{}, err
	}
	if len(rows) == 0 {
		return FieldDef{}, ErrFieldNotFound
	}
	return rows[0], nil
}

// Create agrega una definición. La posición se calcula al final del catálogo.
func (s *Service) Create(ctx context.Context, actorID int64, in CreateInput) (FieldDef, error) {
	key := strings.TrimSpace(in.Key)
	label := strings.TrimSpace(in.Label)
	if !keyPattern.MatchString(key) {
		return FieldDef{}, fmt.Errorf("%w: la clave debe empezar con letra y usar minúsculas, dígitos o guion bajo", ErrInvalidField)
	}
	if reservedKeys[key] {
		return FieldDef{}, fmt.Errorf("%w: %q", ErrKeyReserved, key)
	}
	if label == "" {
		return FieldDef{}, fmt.Errorf("%w: la etiqueta es obligatoria", ErrInvalidField)
	}
	if !in.Type.Valid() {
		return FieldDef{}, fmt.Errorf("%w: tipo de campo desconocido %q", ErrInvalidField, in.Type)
	}
	options, err := encodeOptions(in.Type, in.Options)
	if err != nil {
		return FieldDef{}, err
	}

	var next int
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(position), -1) + 1 FROM field_defs").Scan(&next); err != nil {
		return FieldDef{}, fmt.Errorf("calcular el orden del campo: %w", err)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FieldDef{}, fmt.Errorf("iniciar la transacción de alta de campo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO field_defs (key, label, field_type, options, position, required, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		key, label, string(in.Type), options, next, boolToInt(in.Required),
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return FieldDef{}, ErrFieldKeyTaken
		}
		return FieldDef{}, fmt.Errorf("crear el campo: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return FieldDef{}, fmt.Errorf("obtener el id del campo creado: %w", err)
	}

	def := FieldDef{ID: id, Key: key, Label: label, Type: in.Type, Options: in.Options, Position: next, Required: in.Required, CreatedAt: now, UpdatedAt: now}
	if err := s.audit(ctx, tx, actorID, "field.create", id, "", state(def)); err != nil {
		return FieldDef{}, err
	}
	if err := tx.Commit(); err != nil {
		return FieldDef{}, fmt.Errorf("confirmar el alta del campo: %w", err)
	}
	return def, nil
}

// Update cambia la etiqueta, las opciones o el carácter obligatorio de un campo.
func (s *Service) Update(ctx context.Context, actorID, id int64, in UpdateInput) (FieldDef, error) {
	before, err := s.ByID(ctx, id)
	if err != nil {
		return FieldDef{}, err
	}
	after := before
	if in.Label != nil {
		after.Label = strings.TrimSpace(*in.Label)
		if after.Label == "" {
			return FieldDef{}, fmt.Errorf("%w: la etiqueta no puede quedar vacía", ErrInvalidField)
		}
	}
	if in.Options != nil {
		after.Options = normalizeOptions(*in.Options)
	}
	if in.Required != nil {
		after.Required = *in.Required
	}
	options, err := encodeOptions(after.Type, after.Options)
	if err != nil {
		return FieldDef{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FieldDef{}, fmt.Errorf("iniciar la transacción de edición de campo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE field_defs SET label = ?, options = ?, required = ?, updated_at = ? WHERE id = ?",
		after.Label, options, boolToInt(after.Required), now.Format(time.RFC3339Nano), id); err != nil {
		return FieldDef{}, fmt.Errorf("actualizar el campo: %w", err)
	}
	after.UpdatedAt = now
	if err := s.audit(ctx, tx, actorID, "field.update", id, audit.HashState(state(before)), state(after)); err != nil {
		return FieldDef{}, err
	}
	if err := tx.Commit(); err != nil {
		return FieldDef{}, fmt.Errorf("confirmar la edición del campo: %w", err)
	}
	return after, nil
}

// Reorder fija el orden de presentación según la secuencia de identificadores.
// Los identificadores deben corresponder a campos existentes.
func (s *Service) Reorder(ctx context.Context, actorID int64, ids []int64) error {
	if len(ids) == 0 {
		return fmt.Errorf("%w: el orden viene vacío", ErrInvalidField)
	}
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de reordenamiento: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for position, id := range ids {
		res, err := tx.ExecContext(ctx,
			"UPDATE field_defs SET position = ?, updated_at = ? WHERE id = ?",
			position, now.Format(time.RFC3339Nano), id)
		if err != nil {
			return fmt.Errorf("reordenar el campo %d: %w", id, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("comprobar el reordenamiento del campo %d: %w", id, err)
		}
		if affected == 0 {
			return fmt.Errorf("%w: %d", ErrFieldNotFound, id)
		}
	}
	if err := s.audit(ctx, tx, actorID, "field.reorder", 0, "", fmt.Sprintf(`{"order":%s}`, joinIDs(ids))); err != nil {
		return err
	}
	return tx.Commit()
}

// Disable deja de ofrecer un campo sin eliminar su definición. Los valores ya
// cargados en las fichas de los pacientes se conservan intactos.
func (s *Service) Disable(ctx context.Context, actorID, id int64) error {
	return s.setDisabled(ctx, actorID, id, true)
}

// Enable vuelve a ofrecer un campo deshabilitado.
func (s *Service) Enable(ctx context.Context, actorID, id int64) error {
	return s.setDisabled(ctx, actorID, id, false)
}

func (s *Service) setDisabled(ctx context.Context, actorID, id int64, disabled bool) error {
	before, err := s.ByID(ctx, id)
	if err != nil {
		return err
	}
	if before.Disabled() == disabled {
		return nil
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de cambio de estado del campo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var disabledAt any
	action := "field.enable"
	if disabled {
		disabledAt = now.Format(time.RFC3339Nano)
		action = "field.disable"
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE field_defs SET disabled_at = ?, updated_at = ? WHERE id = ?",
		disabledAt, now.Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("cambiar el estado del campo: %w", err)
	}
	after := before
	if disabled {
		after.DisabledAt = now
	} else {
		after.DisabledAt = time.Time{}
	}
	if err := s.audit(ctx, tx, actorID, action, id, audit.HashState(state(before)), state(after)); err != nil {
		return err
	}
	return tx.Commit()
}

// --- codificación de valores ---

// EncodeValues serializa el mapa de valores de campos configurables a JSON con
// las claves ordenadas, para que el resultado sea determinista.
func EncodeValues(values map[string]string) (string, error) {
	out := map[string]string{}
	for k, v := range values {
		if strings.TrimSpace(k) == "" {
			continue
		}
		out[k] = v
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("codificar los valores de los campos: %w", err)
	}
	return string(encoded), nil
}

// DecodeValues interpreta la columna JSON de valores. Un texto vacío se lee como
// un mapa vacío.
func DecodeValues(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]string{}, nil
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("decodificar los valores de los campos: %w", err)
	}
	return out, nil
}

// --- auxiliares ---

func (s *Service) query(ctx context.Context, query string, args ...any) ([]FieldDef, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar los campos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []FieldDef
	for rows.Next() {
		def, err := scanField(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, def)
	}
	return out, rows.Err()
}

func scanField(row interface{ Scan(dest ...any) error }) (FieldDef, error) {
	var (
		def        FieldDef
		fieldType  string
		options    string
		required   int
		disabledAt sql.NullString
		createdAt  string
		updatedAt  string
	)
	if err := row.Scan(&def.ID, &def.Key, &def.Label, &fieldType, &options, &def.Position,
		&required, &disabledAt, &createdAt, &updatedAt); err != nil {
		return FieldDef{}, fmt.Errorf("leer un campo: %w", err)
	}
	def.Type = FieldType(fieldType)
	def.Options = decodeOptions(options)
	def.Required = required == 1
	if disabledAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, disabledAt.String); err == nil {
			def.DisabledAt = t
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		def.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		def.UpdatedAt = t
	}
	return def, nil
}

// encodeOptions valida y serializa las opciones de un campo select. Los demás
// tipos no llevan opciones.
func encodeOptions(t FieldType, options []string) (string, error) {
	if t != TypeSelect {
		return "[]", nil
	}
	normalized := normalizeOptions(options)
	if len(normalized) == 0 {
		return "", fmt.Errorf("%w: un campo de lista necesita al menos una opción", ErrInvalidField)
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("codificar las opciones del campo: %w", err)
	}
	return string(encoded), nil
}

// normalizeOptions limpia, quita vacíos y deduplica las opciones, respetando el
// orden de entrada.
func normalizeOptions(options []string) []string {
	out := make([]string, 0, len(options))
	seen := map[string]bool{}
	for _, option := range options {
		option = strings.TrimSpace(option)
		if option == "" || seen[option] {
			continue
		}
		seen[option] = true
		out = append(out, option)
	}
	return out
}

// decodeOptions interpreta la columna de opciones. Un valor inválido se lee como
// lista vacía en lugar de romper la consulta.
func decodeOptions(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// audit registra un cambio en el catálogo dentro de la transacción del llamador.
func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, beforeHash, afterState string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "field_def",
		EntityID:   entityID(id),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(afterState),
		Details:    afterState,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del campo: %w", err)
	}
	return nil
}

// state es la vista auditable de un campo.
func state(def FieldDef) string {
	encoded, err := json.Marshal(map[string]any{
		"id": def.ID, "key": def.Key, "label": def.Label, "type": string(def.Type),
		"options": def.Options, "position": def.Position, "required": def.Required, "disabled": def.Disabled(),
	})
	if err != nil {
		return ""
	}
	return string(encoded)
}

func entityID(id int64) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("%d", id)
}

func joinIDs(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("%d", id))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE")
}

// SortedKeys devuelve las claves de un mapa de valores ordenadas. Útil para
// presentar o auditar los valores de forma estable.
func SortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
