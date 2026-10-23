package clinical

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

// Errores de las plantillas de atención.
var (
	// ErrTemplateNotFound indica que la especialidad no existe o que todavía no
	// tiene una plantilla de atención.
	ErrTemplateNotFound = errors.New("la plantilla de la especialidad no existe")
	// ErrInvalidTemplate indica datos inválidos de una sección de la plantilla.
	ErrInvalidTemplate = errors.New("datos de la plantilla inválidos")
)

// Secciones base de una atención. Se siembran en la migración y se referencian
// desde el código por su nombre, no por su posición. El orden de la lista es el
// orden en que la plantilla general las presenta.
const (
	// SectionMotivo es el motivo de consulta.
	SectionMotivo = "motivo_consulta"
	// SectionCurrentIllness es la enfermedad actual.
	SectionCurrentIllness = "enfermedad_actual"
	// SectionBackground son los antecedentes personales y familiares.
	SectionBackground = "antecedentes"
	// SectionBloodPressure es la presión arterial.
	SectionBloodPressure = "presion_arterial"
	// SectionTemperature es la temperatura en grados Celsius.
	SectionTemperature = "temperatura"
	// SectionWeight es el peso en kilogramos.
	SectionWeight = "peso_kg"
	// SectionHeight es la talla en centímetros.
	SectionHeight = "talla_cm"
	// SectionPhysicalExam es el examen físico.
	SectionPhysicalExam = "examen_fisico"
	// SectionDiagnosis es el diagnóstico.
	SectionDiagnosis = "diagnostico"
	// SectionPlan es el plan de manejo.
	SectionPlan = "plan"
	// SectionRecommendations son las recomendaciones al paciente.
	SectionRecommendations = "recomendaciones"
	// SectionFindings es la sección histórica de hallazgos. Las plantillas
	// nuevas usan SectionPhysicalExam, pero una plantilla editada antes de la
	// migración general puede conservarla.
	SectionFindings = "hallazgos"
)

// templateKeyPattern exige una clave en minúsculas, con dígitos y guion bajo:
// identifica de forma estable cada sección dentro de la plantilla.
var templateKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// templateFieldTypes son los tipos admitidos por una sección de la plantilla.
var templateFieldTypes = map[string]bool{
	"text": true, "textarea": true, "number": true, "date": true, "select": true,
}

// EncounterTemplate es la plantilla de atención de una especialidad.
type EncounterTemplate struct {
	ID            int64
	SpecialtyCode string
	Name          string
	Enabled       bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// TemplateField es una sección de la plantilla: motivo de consulta, hallazgos,
// diagnóstico, plan, o cualquier otra que el consultorio defina.
type TemplateField struct {
	ID         int64
	TemplateID int64
	Key        string
	Label      string
	FieldType  string
	Options    []string
	Position   int
	Required   bool
}

// Template es la plantilla de una especialidad con sus secciones ordenadas.
type Template struct {
	Template EncounterTemplate
	Fields   []TemplateField
}

// TemplateFieldInput reúne los datos de una sección al fijar una plantilla.
type TemplateFieldInput struct {
	Key       string
	Label     string
	FieldType string
	Options   []string
	Position  int
	Required  bool
}

// TemplateService administra las plantillas de atención. Es un servicio aparte
// para no alterar clinical.Service ni su constructor.
type TemplateService struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewTemplateService construye el servicio sobre la base dada. El auditor puede
// ser nil en pruebas de esquema, en cuyo caso no se registran eventos.
func NewTemplateService(db *sql.DB, auditor permissions.Auditor) *TemplateService {
	return &TemplateService{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const encounterTemplateColumns = `id, specialty_code, name, enabled, created_at, updated_at`

const templateFieldColumns = `id, template_id, key, label, field_type, options, position, required`

// TemplateForSpecialty devuelve la plantilla de la especialidad con sus
// secciones ordenadas por posición. Devuelve ErrTemplateNotFound si la
// especialidad no existe o no tiene plantilla.
func (s *TemplateService) TemplateForSpecialty(ctx context.Context, specialtyCode string) (Template, error) {
	code := strings.TrimSpace(specialtyCode)
	tmpl, err := s.templateBySpecialty(ctx, code)
	if err != nil {
		return Template{}, err
	}
	fields, err := s.fieldsForTemplate(ctx, tmpl.ID)
	if err != nil {
		return Template{}, err
	}
	return Template{Template: tmpl, Fields: fields}, nil
}

// ListTemplates devuelve todas las plantillas, ordenadas por especialidad.
func (s *TemplateService) ListTemplates(ctx context.Context) ([]EncounterTemplate, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+encounterTemplateColumns+" FROM encounter_templates ORDER BY specialty_code")
	if err != nil {
		return nil, fmt.Errorf("consultar las plantillas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []EncounterTemplate
	for rows.Next() {
		tmpl, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tmpl)
	}
	return out, rows.Err()
}

// SetTemplateFields reemplaza las secciones de la plantilla de una especialidad.
// Crea la plantilla si no existe, tomando como nombre la etiqueta de la
// especialidad. Valida cada sección y rechaza claves repetidas. Todo el cambio y
// su rastro de auditoría se confirman en una sola transacción.
func (s *TemplateService) SetTemplateFields(ctx context.Context, actorID int64, specialtyCode string, fields []TemplateFieldInput) (Template, error) {
	code := strings.TrimSpace(specialtyCode)
	if code == "" {
		return Template{}, fmt.Errorf("%w: falta el código de la especialidad", ErrTemplateNotFound)
	}
	validated, err := validateTemplateFields(fields)
	if err != nil {
		return Template{}, err
	}

	// La plantilla cuelga de una especialidad existente; su etiqueta es el nombre
	// por defecto de la plantilla nueva.
	var label string
	err = s.db.QueryRowContext(ctx, "SELECT label FROM specialties WHERE code = ?", code).Scan(&label)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, fmt.Errorf("%w: %q", ErrTemplateNotFound, code)
	}
	if err != nil {
		return Template{}, fmt.Errorf("consultar la especialidad de la plantilla: %w", err)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Template{}, fmt.Errorf("iniciar la transacción de la plantilla: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		templateID   int64
		templateName string
	)
	err = tx.QueryRowContext(ctx, "SELECT id, name FROM encounter_templates WHERE specialty_code = ?", code).
		Scan(&templateID, &templateName)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		templateName = label
		res, insErr := tx.ExecContext(ctx,
			`INSERT INTO encounter_templates (specialty_code, name, enabled, created_at, updated_at)
			 VALUES (?, ?, 1, ?, ?)`,
			code, templateName, stamp(now), stamp(now))
		if insErr != nil {
			return Template{}, fmt.Errorf("crear la plantilla de la especialidad: %w", insErr)
		}
		templateID, err = res.LastInsertId()
		if err != nil {
			return Template{}, fmt.Errorf("obtener el id de la plantilla: %w", err)
		}
	case err != nil:
		return Template{}, fmt.Errorf("consultar la plantilla de la especialidad: %w", err)
	default:
		if _, err := tx.ExecContext(ctx,
			"UPDATE encounter_templates SET updated_at = ? WHERE id = ?", stamp(now), templateID); err != nil {
			return Template{}, fmt.Errorf("marcar la plantilla como actualizada: %w", err)
		}
	}

	// Las secciones viejas no se editan una por una: se reemplazan por completo.
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM encounter_template_fields WHERE template_id = ?", templateID); err != nil {
		return Template{}, fmt.Errorf("limpiar las secciones anteriores: %w", err)
	}

	stored := make([]TemplateField, 0, len(validated))
	for _, in := range validated {
		options, err := encodeTemplateOptions(in.Options)
		if err != nil {
			return Template{}, err
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			templateID, in.Key, in.Label, in.FieldType, options, in.Position, boolToInt(in.Required))
		if err != nil {
			return Template{}, fmt.Errorf("guardar la sección %q: %w", in.Key, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Template{}, fmt.Errorf("obtener el id de la sección %q: %w", in.Key, err)
		}
		stored = append(stored, TemplateField{
			ID: id, TemplateID: templateID, Key: in.Key, Label: in.Label,
			FieldType: in.FieldType, Options: in.Options, Position: in.Position, Required: in.Required,
		})
	}
	sort.SliceStable(stored, func(i, j int) bool {
		if stored[i].Position != stored[j].Position {
			return stored[i].Position < stored[j].Position
		}
		return stored[i].ID < stored[j].ID
	})

	after := Template{
		Template: EncounterTemplate{ID: templateID, SpecialtyCode: code, Name: templateName, Enabled: true, UpdatedAt: now},
		Fields:   stored,
	}
	if err := s.audit(ctx, tx, actorID, after); err != nil {
		return Template{}, err
	}
	if err := tx.Commit(); err != nil {
		return Template{}, fmt.Errorf("confirmar la plantilla: %w", err)
	}

	return s.TemplateForSpecialty(ctx, code)
}

// --- auxiliares ---

func (s *TemplateService) templateBySpecialty(ctx context.Context, code string) (EncounterTemplate, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+encounterTemplateColumns+" FROM encounter_templates WHERE specialty_code = ?", code)
	tmpl, err := scanTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return EncounterTemplate{}, fmt.Errorf("%w: %q", ErrTemplateNotFound, code)
	}
	return tmpl, err
}

func (s *TemplateService) fieldsForTemplate(ctx context.Context, id int64) ([]TemplateField, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+templateFieldColumns+" FROM encounter_template_fields WHERE template_id = ? ORDER BY position, id", id)
	if err != nil {
		return nil, fmt.Errorf("consultar las secciones de la plantilla: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []TemplateField
	for rows.Next() {
		field, err := scanTemplateField(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, field)
	}
	return out, rows.Err()
}

func scanTemplate(row interface{ Scan(dest ...any) error }) (EncounterTemplate, error) {
	var (
		tmpl      EncounterTemplate
		enabled   int
		createdAt string
		updatedAt string
	)
	if err := row.Scan(&tmpl.ID, &tmpl.SpecialtyCode, &tmpl.Name, &enabled, &createdAt, &updatedAt); err != nil {
		return EncounterTemplate{}, err
	}
	tmpl.Enabled = enabled == 1
	tmpl.CreatedAt = parseTime(createdAt)
	tmpl.UpdatedAt = parseTime(updatedAt)
	return tmpl, nil
}

func scanTemplateField(row interface{ Scan(dest ...any) error }) (TemplateField, error) {
	var (
		field    TemplateField
		options  string
		required int
	)
	if err := row.Scan(&field.ID, &field.TemplateID, &field.Key, &field.Label,
		&field.FieldType, &options, &field.Position, &required); err != nil {
		return TemplateField{}, fmt.Errorf("leer una sección de la plantilla: %w", err)
	}
	field.Options = decodeTemplateOptions(options)
	field.Required = required == 1
	return field, nil
}

// validateTemplateFields valida y normaliza las secciones antes de tocar la
// base. La clave identifica la sección, la etiqueta la muestra y el tipo define
// cómo se completa; una clave repetida dentro de la plantilla no es válida.
func validateTemplateFields(fields []TemplateFieldInput) ([]TemplateFieldInput, error) {
	seen := make(map[string]bool, len(fields))
	out := make([]TemplateFieldInput, 0, len(fields))
	for _, in := range fields {
		key := strings.TrimSpace(in.Key)
		label := strings.TrimSpace(in.Label)
		fieldType := strings.TrimSpace(in.FieldType)
		if !templateKeyPattern.MatchString(key) {
			return nil, fmt.Errorf("%w: la clave debe empezar con letra y usar minúsculas, dígitos o guion bajo", ErrInvalidTemplate)
		}
		if seen[key] {
			return nil, fmt.Errorf("%w: la clave %q se repite", ErrInvalidTemplate, key)
		}
		seen[key] = true
		if label == "" {
			return nil, fmt.Errorf("%w: la etiqueta de %q es obligatoria", ErrInvalidTemplate, key)
		}
		if !templateFieldTypes[fieldType] {
			return nil, fmt.Errorf("%w: tipo de sección desconocido %q", ErrInvalidTemplate, fieldType)
		}
		out = append(out, TemplateFieldInput{
			Key: key, Label: label, FieldType: fieldType,
			Options: in.Options, Position: in.Position, Required: in.Required,
		})
	}
	return out, nil
}

// encodeTemplateOptions serializa las opciones de una sección a JSON, con los
// vacíos quitados y sin repetidos.
func encodeTemplateOptions(options []string) (string, error) {
	normalized := normalizeTemplateOptions(options)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("codificar las opciones de la sección: %w", err)
	}
	return string(encoded), nil
}

func normalizeTemplateOptions(options []string) []string {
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

// decodeTemplateOptions interpreta la columna de opciones. Un valor inválido se
// lee como lista vacía en lugar de romper la consulta.
func decodeTemplateOptions(raw string) []string {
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

// templateState es la vista auditable de la plantilla y sus secciones.
func templateState(t Template) string {
	fields := make([]map[string]any, 0, len(t.Fields))
	for _, f := range t.Fields {
		fields = append(fields, map[string]any{
			"key": f.Key, "label": f.Label, "type": f.FieldType,
			"options": f.Options, "position": f.Position, "required": f.Required,
		})
	}
	encoded, err := json.Marshal(map[string]any{
		"id": t.Template.ID, "specialty_code": t.Template.SpecialtyCode,
		"name": t.Template.Name, "enabled": t.Template.Enabled, "fields": fields,
	})
	if err != nil {
		return ""
	}
	return string(encoded)
}

// audit registra el cambio de la plantilla dentro de la transacción del llamador.
func (s *TemplateService) audit(ctx context.Context, tx *sql.Tx, actorID int64, after Template) error {
	if s.auditor == nil {
		return nil
	}
	state := templateState(after)
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "encounter.template.set",
		EntityType: "encounter_template",
		EntityID:   fmt.Sprintf("%d", after.Template.ID),
		BeforeHash: "",
		AfterHash:  audit.HashState(state),
		Details:    state,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la plantilla: %w", err)
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
