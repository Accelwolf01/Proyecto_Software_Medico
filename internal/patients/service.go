// Package patients administra la ficha administrativa del paciente.
//
// Esta capa guarda datos administrativos y mutables: identificación y contacto.
// La información clínica es aditiva e inmutable y no vive acá.
//
// Los campos configurables del consultorio se guardan en la columna JSON de
// valores. Deshabilitar un campo del catálogo no borra los valores ya cargados
// en las fichas: esta capa conserva los valores de los campos deshabilitados
// cuando una ficha se vuelve a editar.
package patients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores del padrón de pacientes.
var (
	// ErrPatientNotFound indica que no existe un paciente con ese identificador.
	ErrPatientNotFound = errors.New("el paciente no existe")
	// ErrDocumentTaken indica que ya hay un paciente con ese documento.
	ErrDocumentTaken = errors.New("ya existe un paciente con ese documento")
	// ErrInvalidPatient indica datos de paciente inválidos.
	ErrInvalidPatient = errors.New("datos de paciente inválidos")
	// ErrAlreadyDeceased indica que la ficha ya está marcada como fallecida.
	ErrAlreadyDeceased = errors.New("el paciente ya está marcado como fallecido")
)

// Patient es la ficha administrativa de un paciente.
type Patient struct {
	ID                    int64
	FullName              string
	DocumentType          string
	DocumentNumber        string
	BirthDate             string
	Phone                 string
	Address               string
	Email                 string
	EmergencyContactName  string
	EmergencyContactPhone string
	FieldValues           map[string]string
	DisabledAt            time.Time
	// DeceasedAt guarda la fecha del fallecimiento (YYYY-MM-DD). Vacío mientras
	// el titular esté vivo. Los otros tres campos son la constancia interna.
	DeceasedAt         string
	DeceasedReason     string
	DeceasedRecordedBy int64
	DeceasedRecordedAt time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Disabled informa si el paciente está deshabilitado.
func (p Patient) Disabled() bool { return !p.DisabledAt.IsZero() }

// Deceased informa si la ficha está marcada como fallecida.
func (p Patient) Deceased() bool { return strings.TrimSpace(p.DeceasedAt) != "" }

// Input reúne los datos administrativos de alta o edición. FieldValues lleva
// solo los valores de los campos configurables vigentes.
type Input struct {
	FullName              string
	DocumentType          string
	DocumentNumber        string
	BirthDate             string
	Phone                 string
	Address               string
	Email                 string
	EmergencyContactName  string
	EmergencyContactPhone string
	FieldValues           map[string]string
}

// ListQuery describe una búsqueda en el padrón.
type ListQuery struct {
	// Query busca en nombre, documento y valores de campos configurables.
	Query string
	// IncludeDisabled agrega los pacientes deshabilitados al resultado.
	IncludeDisabled bool
}

// Service administra el padrón de pacientes.
type Service struct {
	db      *sql.DB
	fields  *fields.Service
	auditor permissions.Auditor
	now     func() time.Time
}

// NewService construye el servicio sobre la base y el catálogo de campos dados.
func NewService(db *sql.DB, fieldService *fields.Service, auditor permissions.Auditor) *Service {
	return &Service{db: db, fields: fieldService, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const columns = `id, full_name, document_type, document_number, birth_date, phone, address, email,
	emergency_contact_name, emergency_contact_phone, field_values, disabled_at, created_at, updated_at,
	deceased_at, deceased_reason, deceased_recorded_by, deceased_recorded_at`

// Get busca un paciente por su identificador.
func (s *Service) Get(ctx context.Context, id int64) (Patient, error) {
	rows, err := s.query(ctx, "SELECT "+columns+" FROM patients WHERE id = ?", id)
	if err != nil {
		return Patient{}, err
	}
	if len(rows) == 0 {
		return Patient{}, ErrPatientNotFound
	}
	return rows[0], nil
}

// List devuelve los pacientes que coinciden con la búsqueda. Sin texto busca
// todo el padrón vigente, ordenado por nombre.
func (s *Service) List(ctx context.Context, q ListQuery) ([]Patient, error) {
	term := strings.TrimSpace(q.Query)
	like := "%" + escapeLike(term) + "%"

	query := "SELECT " + columns + " FROM patients WHERE 1 = 1"
	args := []any{}
	if !q.IncludeDisabled {
		query += " AND disabled_at IS NULL"
	}
	if term != "" {
		query += ` AND (
			full_name LIKE ? ESCAPE '\' OR
			document_number LIKE ? ESCAPE '\' OR
			EXISTS (SELECT 1 FROM json_each(patients.field_values) je WHERE je.value LIKE ? ESCAPE '\')
		)`
		args = append(args, like, like, like)
	}
	query += " ORDER BY full_name COLLATE NOCASE, id"

	return s.query(ctx, query, args...)
}

// Create registra un paciente. Los valores de campos configurables solo pueden
// referirse a campos existentes.
func (s *Service) Create(ctx context.Context, actorID int64, in Input) (Patient, error) {
	clean, values, err := s.prepare(ctx, in, nil)
	if err != nil {
		return Patient{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Patient{}, fmt.Errorf("iniciar la transacción de alta de paciente: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patients (full_name, document_type, document_number, birth_date, phone, address, email,
			emergency_contact_name, emergency_contact_phone, field_values, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		clean.FullName, clean.DocumentType, clean.DocumentNumber, clean.BirthDate, clean.Phone, clean.Address, clean.Email,
		clean.EmergencyContactName, clean.EmergencyContactPhone, values,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return Patient{}, ErrDocumentTaken
		}
		return Patient{}, fmt.Errorf("crear el paciente: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Patient{}, fmt.Errorf("obtener el id del paciente creado: %w", err)
	}

	created := clean
	created.ID = id
	created.CreatedAt = now
	created.UpdatedAt = now
	created.FieldValues = decodeValues(values)

	if err := s.audit(ctx, tx, actorID, "patient.create", id, "", snapshot(created)); err != nil {
		return Patient{}, err
	}
	if err := tx.Commit(); err != nil {
		return Patient{}, fmt.Errorf("confirmar el alta del paciente: %w", err)
	}
	return created, nil
}

// Update edita los datos administrativos. Los valores de los campos que hoy
// están deshabilitados se conservan, aunque el formulario ya no los ofrezca.
func (s *Service) Update(ctx context.Context, actorID, id int64, in Input) (Patient, error) {
	before, err := s.Get(ctx, id)
	if err != nil {
		return Patient{}, err
	}
	clean, values, err := s.prepare(ctx, in, before.FieldValues)
	if err != nil {
		return Patient{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Patient{}, fmt.Errorf("iniciar la transacción de edición de paciente: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx,
		`UPDATE patients SET full_name = ?, document_type = ?, document_number = ?, birth_date = ?, phone = ?,
			address = ?, email = ?, emergency_contact_name = ?, emergency_contact_phone = ?, field_values = ?, updated_at = ?
		 WHERE id = ?`,
		clean.FullName, clean.DocumentType, clean.DocumentNumber, clean.BirthDate, clean.Phone, clean.Address, clean.Email,
		clean.EmergencyContactName, clean.EmergencyContactPhone, values, now.Format(time.RFC3339Nano), id)
	if err != nil {
		if isUniqueViolation(err) {
			return Patient{}, ErrDocumentTaken
		}
		return Patient{}, fmt.Errorf("actualizar el paciente: %w", err)
	}

	after := clean
	after.ID = id
	after.CreatedAt = before.CreatedAt
	after.UpdatedAt = now
	after.DisabledAt = before.DisabledAt
	after.DeceasedAt = before.DeceasedAt
	after.DeceasedReason = before.DeceasedReason
	after.DeceasedRecordedBy = before.DeceasedRecordedBy
	after.DeceasedRecordedAt = before.DeceasedRecordedAt
	after.FieldValues = decodeValues(values)

	if err := s.audit(ctx, tx, actorID, "patient.update", id, audit.HashState(snapshot(before)), snapshot(after)); err != nil {
		return Patient{}, err
	}
	if err := tx.Commit(); err != nil {
		return Patient{}, fmt.Errorf("confirmar la edición del paciente: %w", err)
	}
	return after, nil
}

// DeceasedInput registra el fallecimiento del titular. La fecha es la del
// fallecimiento, no la del registro; el motivo queda en la constancia interna.
type DeceasedInput struct {
	Date   string
	Reason string
}

// MarkDeceased marca la ficha como fallecida. El fallecimiento habilita el
// acceso de familiares y causahabientes (Ley 1581, art. 24, parágrafo), así que
// exige motivo y deja constancia de quién y cuándo lo registró. No se puede
// marcar dos veces: una corrección exige una decisión explícita.
func (s *Service) MarkDeceased(ctx context.Context, actorID, id int64, in DeceasedInput) (Patient, error) {
	before, err := s.Get(ctx, id)
	if err != nil {
		return Patient{}, err
	}
	if before.Deceased() {
		return Patient{}, ErrAlreadyDeceased
	}
	date := strings.TrimSpace(in.Date)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Patient{}, fmt.Errorf("%w: el motivo del fallecimiento es obligatorio", ErrInvalidPatient)
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return Patient{}, fmt.Errorf("%w: la fecha del fallecimiento debe tener el formato AAAA-MM-DD", ErrInvalidPatient)
	}
	now := s.now()
	if date > now.In(time.Local).Format("2006-01-02") {
		return Patient{}, fmt.Errorf("%w: la fecha del fallecimiento no puede ser futura", ErrInvalidPatient)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Patient{}, fmt.Errorf("iniciar la transacción del fallecimiento: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE patients SET deceased_at = ?, deceased_reason = ?, deceased_recorded_by = ?,
			deceased_recorded_at = ?, updated_at = ? WHERE id = ?`,
		date, reason, actorID, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), id); err != nil {
		return Patient{}, fmt.Errorf("registrar el fallecimiento: %w", err)
	}

	after := before
	after.DeceasedAt = date
	after.DeceasedReason = reason
	after.DeceasedRecordedBy = actorID
	after.DeceasedRecordedAt = now
	after.UpdatedAt = now

	if err := s.audit(ctx, tx, actorID, "patient.deceased", id, audit.HashState(snapshot(before)), snapshot(after)); err != nil {
		return Patient{}, err
	}
	if err := tx.Commit(); err != nil {
		return Patient{}, fmt.Errorf("confirmar el fallecimiento: %w", err)
	}
	return after, nil
}

// Disable deja de ofrecer un paciente sin eliminar su ficha.
func (s *Service) Disable(ctx context.Context, actorID, id int64) error {
	return s.setDisabled(ctx, actorID, id, true)
}

// Enable vuelve a ofrecer un paciente deshabilitado.
func (s *Service) Enable(ctx context.Context, actorID, id int64) error {
	return s.setDisabled(ctx, actorID, id, false)
}

func (s *Service) setDisabled(ctx context.Context, actorID, id int64, disabled bool) error {
	before, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if before.Disabled() == disabled {
		return nil
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de cambio de estado del paciente: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var disabledAt any
	action := "patient.enable"
	if disabled {
		disabledAt = now.Format(time.RFC3339Nano)
		action = "patient.disable"
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE patients SET disabled_at = ?, updated_at = ? WHERE id = ?",
		disabledAt, now.Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("cambiar el estado del paciente: %w", err)
	}
	after := before
	if disabled {
		after.DisabledAt = now
	} else {
		after.DisabledAt = time.Time{}
	}
	after.UpdatedAt = now
	if err := s.audit(ctx, tx, actorID, action, id, audit.HashState(snapshot(before)), snapshot(after)); err != nil {
		return err
	}
	return tx.Commit()
}

// prepare normaliza y valida la entrada. existing son los valores actuales, si
// los hay: de ahí se conservan los de campos hoy deshabilitados.
func (s *Service) prepare(ctx context.Context, in Input, existing map[string]string) (Patient, string, error) {
	clean := Patient{
		FullName:              strings.TrimSpace(in.FullName),
		DocumentType:          strings.TrimSpace(in.DocumentType),
		DocumentNumber:        strings.TrimSpace(in.DocumentNumber),
		BirthDate:             strings.TrimSpace(in.BirthDate),
		Phone:                 strings.TrimSpace(in.Phone),
		Address:               strings.TrimSpace(in.Address),
		Email:                 strings.TrimSpace(in.Email),
		EmergencyContactName:  strings.TrimSpace(in.EmergencyContactName),
		EmergencyContactPhone: strings.TrimSpace(in.EmergencyContactPhone),
	}
	if clean.FullName == "" {
		return Patient{}, "", fmt.Errorf("%w: el nombre es obligatorio", ErrInvalidPatient)
	}
	if clean.BirthDate != "" {
		if _, err := time.Parse("2006-01-02", clean.BirthDate); err != nil {
			return Patient{}, "", fmt.Errorf("%w: la fecha de nacimiento debe ser YYYY-MM-DD", ErrInvalidPatient)
		}
	}

	defs, err := s.fields.List(ctx)
	if err != nil {
		return Patient{}, "", err
	}
	known := make(map[string]fields.FieldDef, len(defs))
	for _, def := range defs {
		known[def.Key] = def
	}

	merged := map[string]string{}
	// Conservar los valores de los campos que hoy están deshabilitados.
	for key, value := range existing {
		if def, ok := known[key]; ok && def.Disabled() {
			merged[key] = value
		}
	}
	// Aplicar los valores de los campos vigentes.
	for key, value := range in.FieldValues {
		def, ok := known[key]
		if !ok {
			return Patient{}, "", fmt.Errorf("%w: el campo %q no existe en el catálogo", ErrInvalidPatient, key)
		}
		if def.Disabled() {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		merged[key] = value
	}
	// Exigir los campos marcados como obligatorios.
	for _, def := range defs {
		if def.Disabled() || !def.Required {
			continue
		}
		if merged[def.Key] == "" {
			return Patient{}, "", fmt.Errorf("%w: el campo obligatorio %q no tiene valor", ErrInvalidPatient, def.Key)
		}
	}

	encoded, err := fields.EncodeValues(merged)
	if err != nil {
		return Patient{}, "", err
	}
	clean.FieldValues = merged
	return clean, encoded, nil
}

func (s *Service) query(ctx context.Context, query string, args ...any) ([]Patient, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar pacientes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Patient
	for rows.Next() {
		p, err := scanPatient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanPatient(row interface{ Scan(dest ...any) error }) (Patient, error) {
	var (
		p                Patient
		rawValues        string
		disabledAt       sql.NullString
		createdAt        string
		updatedAt        string
		deceasedAt       sql.NullString
		deceasedReason   sql.NullString
		deceasedBy       sql.NullInt64
		deceasedRecorded sql.NullString
	)
	if err := row.Scan(&p.ID, &p.FullName, &p.DocumentType, &p.DocumentNumber, &p.BirthDate, &p.Phone,
		&p.Address, &p.Email, &p.EmergencyContactName, &p.EmergencyContactPhone, &rawValues,
		&disabledAt, &createdAt, &updatedAt,
		&deceasedAt, &deceasedReason, &deceasedBy, &deceasedRecorded); err != nil {
		return Patient{}, fmt.Errorf("leer un paciente: %w", err)
	}
	p.FieldValues = decodeValues(rawValues)
	if disabledAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, disabledAt.String); err == nil {
			p.DisabledAt = t
		}
	}
	if deceasedAt.Valid {
		p.DeceasedAt = deceasedAt.String
	}
	if deceasedReason.Valid {
		p.DeceasedReason = deceasedReason.String
	}
	if deceasedBy.Valid {
		p.DeceasedRecordedBy = deceasedBy.Int64
	}
	if deceasedRecorded.Valid {
		if t, err := time.Parse(time.RFC3339Nano, deceasedRecorded.String); err == nil {
			p.DeceasedRecordedAt = t
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		p.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		p.UpdatedAt = t
	}
	return p, nil
}

func decodeValues(raw string) map[string]string {
	values, err := fields.DecodeValues(raw)
	if err != nil {
		return map[string]string{}
	}
	return values
}

// snapshot es la vista auditable de un paciente. El documento se enmascara para
// no duplicar el número completo en la bitácora.
func snapshot(p Patient) string {
	return fmt.Sprintf(`{"id":%d,"full_name":%q,"document":%q,"phone":%q,"disabled":%t,"deceased":%q,"fields":[%q]}`,
		p.ID, p.FullName, maskDocument(p.DocumentNumber), p.Phone, p.Disabled(), p.DeceasedAt,
		strings.Join(fields.SortedKeys(p.FieldValues), `","`))
}

func maskDocument(document string) string {
	document = strings.TrimSpace(document)
	if len(document) <= 4 {
		return document
	}
	return "***" + document[len(document)-4:]
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, beforeHash, afterState string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "patient",
		EntityID:   fmt.Sprintf("%d", id),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(afterState),
		Details:    afterState,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del paciente: %w", err)
	}
	return nil
}

// escapeLike neutraliza los comodines del texto de búsqueda.
func escapeLike(term string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(term)
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE")
}
