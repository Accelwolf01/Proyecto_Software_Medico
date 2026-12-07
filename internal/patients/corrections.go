package patients

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// Errores de las correcciones administrativas.
var (
	// ErrInvalidCorrection indica datos de corrección administrativa inválidos.
	ErrInvalidCorrection = errors.New("datos de corrección administrativa inválidos")
	// ErrNoCorrection indica que la corrección pedida no cambia nada: el dato ya
	// tiene ese valor.
	ErrNoCorrection = errors.New("el dato ya tiene ese valor, no hay nada que corregir")
)

// correctionFieldPrefix marca un cambio dirigido a un campo configurable del
// catálogo. Una clave sin prefijo nombra una columna administrativa de la ficha.
const correctionFieldPrefix = "field:"

// administrativeColumnLabels da un rótulo legible, en español, a cada columna
// administrativa de la ficha. Es lo que se muestra y se guarda como etiqueta del
// dato corregido.
var administrativeColumnLabels = map[string]string{
	"full_name":               "Nombre completo",
	"document_type":           "Tipo de documento",
	"document_number":         "Número de documento",
	"birth_date":              "Fecha de nacimiento",
	"phone":                   "Teléfono",
	"address":                 "Dirección",
	"email":                   "Correo electrónico",
	"emergency_contact_name":  "Nombre del contacto de emergencia",
	"emergency_contact_phone": "Teléfono del contacto de emergencia",
}

// CorrectionInput reúne la solicitud de corrección y los cambios pedidos.
//
// Changes asocia la clave del dato con su valor nuevo. La clave de un cambio es
// o bien una columna administrativa (clave plana, por ejemplo "phone") o bien un
// campo configurable del catálogo (clave con el prefijo "field:", por ejemplo
// "field:eps"). Cualquier otra clave plana es un campo inexistente.
type CorrectionInput struct {
	// RequestedBy es quién pidió la corrección: "titular", "representante", ...
	RequestedBy string
	// Reason es el motivo o la solicitud tal como la formuló quien la pidió.
	Reason string
	// Changes asocia cada dato corregido con su valor nuevo.
	Changes map[string]string
}

// CorrectionChange es el antes y el después de un dato corregido.
type CorrectionChange struct {
	FieldKey   string
	FieldLabel string
	Before     string
	After      string
}

// AdministrativeCorrection es el registro inmutable de una corrección de datos
// administrativos hecha a solicitud del titular.
type AdministrativeCorrection struct {
	ID          int64
	PatientID   int64
	CorrectedBy int64
	RequestedBy string
	Reason      string
	CreatedAt   time.Time
	Changes     []CorrectionChange
}

const administrativeCorrectionColumns = `id, patient_id, requested_by, reason, corrected_by, created_at`

// CorrectAdministrativeData corrige datos administrativos de la ficha a
// solicitud del titular y registra la corrección de forma inmutable.
//
// Garantía: este método solo escribe en la tabla patients y en las dos tablas de
// correcciones administrativas. Nunca escribe en clinical_records ni en ninguna
// tabla clínica: corrige la ficha administrativa, no el acto clínico.
func (s *Service) CorrectAdministrativeData(ctx context.Context, actorID, patientID int64, in CorrectionInput) (AdministrativeCorrection, error) {
	requestedBy := strings.TrimSpace(in.RequestedBy)
	reason := strings.TrimSpace(in.Reason)
	if requestedBy == "" || reason == "" {
		return AdministrativeCorrection{}, fmt.Errorf("%w: quién solicita y el motivo son obligatorios", ErrInvalidCorrection)
	}
	if len(in.Changes) == 0 {
		return AdministrativeCorrection{}, fmt.Errorf("%w: no hay cambios para corregir", ErrInvalidCorrection)
	}

	before, err := s.Get(ctx, patientID)
	if err != nil {
		return AdministrativeCorrection{}, err
	}

	// Armar el estado completo a partir del actual y aplicar encima los cambios
	// pedidos. Cada clave se resuelve contra una columna administrativa o contra
	// un campo configurable (prefijo "field:").
	full := Input{
		FullName:              before.FullName,
		DocumentType:          before.DocumentType,
		DocumentNumber:        before.DocumentNumber,
		BirthDate:             before.BirthDate,
		Phone:                 before.Phone,
		Address:               before.Address,
		Email:                 before.Email,
		EmergencyContactName:  before.EmergencyContactName,
		EmergencyContactPhone: before.EmergencyContactPhone,
		FieldValues:           copyValues(before.FieldValues),
	}
	for key, value := range in.Changes {
		if strings.HasPrefix(key, correctionFieldPrefix) {
			fieldKey := strings.TrimPrefix(key, correctionFieldPrefix)
			if fieldKey == "" {
				return AdministrativeCorrection{}, fmt.Errorf("%w: el campo %q no existe", ErrInvalidPatient, key)
			}
			full.FieldValues[fieldKey] = value
			continue
		}
		if err := applyColumn(&full, key, value); err != nil {
			return AdministrativeCorrection{}, err
		}
	}

	// Validar y normalizar el estado resultante completo: campos obligatorios,
	// pertenencia al catálogo y formato de la fecha de nacimiento. Se conservan
	// los valores de los campos hoy deshabilitados, como en una edición normal;
	// la unicidad del documento la impone el UPDATE de abajo.
	clean, values, err := s.prepare(ctx, full, before.FieldValues)
	if err != nil {
		return AdministrativeCorrection{}, err
	}

	now := s.now()
	after := clean
	after.ID = patientID
	after.CreatedAt = before.CreatedAt
	after.UpdatedAt = now
	after.DisabledAt = before.DisabledAt
	after.FieldValues = decodeValues(values)

	// Comparar el antes con el después preparado y quedarnos solo con los cambios
	// que efectivamente cambian algo. Si ninguno cambia, no hay nada que hacer.
	changes, err := s.effectiveChanges(ctx, in.Changes, before, after)
	if err != nil {
		return AdministrativeCorrection{}, err
	}
	if len(changes) == 0 {
		return AdministrativeCorrection{}, ErrNoCorrection
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AdministrativeCorrection{}, fmt.Errorf("iniciar la transacción de la corrección administrativa: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE patients SET full_name = ?, document_type = ?, document_number = ?, birth_date = ?, phone = ?,
			address = ?, email = ?, emergency_contact_name = ?, emergency_contact_phone = ?, field_values = ?, updated_at = ?
		 WHERE id = ?`,
		after.FullName, after.DocumentType, after.DocumentNumber, after.BirthDate, after.Phone, after.Address, after.Email,
		after.EmergencyContactName, after.EmergencyContactPhone, values, now.Format(time.RFC3339Nano), patientID); err != nil {
		if isUniqueViolation(err) {
			return AdministrativeCorrection{}, ErrDocumentTaken
		}
		return AdministrativeCorrection{}, fmt.Errorf("actualizar el paciente: %w", err)
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_administrative_corrections (patient_id, requested_by, reason, corrected_by, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		patientID, requestedBy, reason, actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return AdministrativeCorrection{}, fmt.Errorf("registrar la corrección administrativa: %w", err)
	}
	correctionID, err := res.LastInsertId()
	if err != nil {
		return AdministrativeCorrection{}, fmt.Errorf("obtener el id de la corrección administrativa: %w", err)
	}

	for _, change := range changes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO patient_administrative_correction_changes (correction_id, field_key, field_label, before_value, after_value)
			 VALUES (?, ?, ?, ?, ?)`,
			correctionID, change.FieldKey, change.FieldLabel, change.Before, change.After); err != nil {
			return AdministrativeCorrection{}, fmt.Errorf("registrar el detalle de la corrección administrativa: %w", err)
		}
	}

	if err := s.audit(ctx, tx, actorID, "patient.administrative_correction", patientID, audit.HashState(snapshot(before)), snapshot(after)); err != nil {
		return AdministrativeCorrection{}, err
	}
	if err := tx.Commit(); err != nil {
		return AdministrativeCorrection{}, fmt.Errorf("confirmar la corrección administrativa: %w", err)
	}

	return AdministrativeCorrection{
		ID: correctionID, PatientID: patientID, CorrectedBy: actorID,
		RequestedBy: requestedBy, Reason: reason, CreatedAt: now, Changes: changes,
	}, nil
}

// AdministrativeCorrections devuelve las correcciones administrativas del
// paciente, de la más reciente a la más antigua, con su detalle.
func (s *Service) AdministrativeCorrections(ctx context.Context, patientID int64) ([]AdministrativeCorrection, error) {
	if err := s.requirePatient(ctx, patientID); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx,
		"SELECT "+administrativeCorrectionColumns+
			" FROM patient_administrative_corrections WHERE patient_id = ? ORDER BY created_at DESC, id DESC",
		patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las correcciones administrativas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []AdministrativeCorrection
	for rows.Next() {
		var (
			correction AdministrativeCorrection
			createdAt  string
		)
		if err := rows.Scan(&correction.ID, &correction.PatientID, &correction.RequestedBy, &correction.Reason,
			&correction.CorrectedBy, &createdAt); err != nil {
			return nil, fmt.Errorf("leer una corrección administrativa: %w", err)
		}
		correction.CreatedAt = parseTime(createdAt)
		out = append(out, correction)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Liberar la consulta antes de pedir el detalle: la base admite una sola
	// conexión, así que no se puede consultar mientras el cursor siga abierto.
	if err := rows.Close(); err != nil {
		return nil, err
	}

	for i := range out {
		changes, err := s.correctionChanges(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Changes = changes
	}
	return out, nil
}

// correctionChanges lee el detalle de una corrección en orden de inserción.
func (s *Service) correctionChanges(ctx context.Context, correctionID int64) ([]CorrectionChange, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT field_key, field_label, before_value, after_value
		 FROM patient_administrative_correction_changes WHERE correction_id = ? ORDER BY id`,
		correctionID)
	if err != nil {
		return nil, fmt.Errorf("consultar el detalle de la corrección administrativa: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []CorrectionChange
	for rows.Next() {
		var change CorrectionChange
		if err := rows.Scan(&change.FieldKey, &change.FieldLabel, &change.Before, &change.After); err != nil {
			return nil, fmt.Errorf("leer el detalle de la corrección administrativa: %w", err)
		}
		out = append(out, change)
	}
	return out, rows.Err()
}

// effectiveChanges compara el antes con el después, dato por dato, para los
// cambios pedidos. Descarta los que no cambian nada y etiqueta cada uno con un
// rótulo legible: el de la columna administrativa o el del catálogo de campos.
func (s *Service) effectiveChanges(ctx context.Context, requested map[string]string, before, after Patient) ([]CorrectionChange, error) {
	labels, err := s.fieldLabels(ctx)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(requested))
	for key := range requested {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var changes []CorrectionChange
	for _, key := range keys {
		if strings.HasPrefix(key, correctionFieldPrefix) {
			fieldKey := strings.TrimPrefix(key, correctionFieldPrefix)
			from := before.FieldValues[fieldKey]
			to := after.FieldValues[fieldKey]
			if from == to {
				continue
			}
			label := labels[fieldKey]
			if label == "" {
				label = fieldKey
			}
			changes = append(changes, CorrectionChange{FieldKey: fieldKey, FieldLabel: label, Before: from, After: to})
			continue
		}
		from, ok := columnValue(before, key)
		if !ok {
			// La dirección del cambio ya se validó antes de llegar acá.
			continue
		}
		to, _ := columnValue(after, key)
		if from == to {
			continue
		}
		changes = append(changes, CorrectionChange{
			FieldKey: key, FieldLabel: administrativeColumnLabels[key], Before: from, After: to,
		})
	}
	return changes, nil
}

// fieldLabels arma el mapa clave -> rótulo del catálogo de campos configurables.
// Se usa el rótulo del catálogo para etiquetar el detalle de la corrección.
func (s *Service) fieldLabels(ctx context.Context) (map[string]string, error) {
	defs, err := s.fields.List(ctx)
	if err != nil {
		return nil, err
	}
	labels := make(map[string]string, len(defs))
	for _, def := range defs {
		labels[def.Key] = def.Label
	}
	return labels, nil
}

// applyColumn resuelve una clave administrativa plana y la escribe en el estado
// en construcción. Una clave que no corresponde a ninguna columna administrativa
// es un campo inexistente.
func applyColumn(full *Input, key, value string) error {
	switch key {
	case "full_name":
		full.FullName = value
	case "document_type":
		full.DocumentType = value
	case "document_number":
		full.DocumentNumber = value
	case "birth_date":
		full.BirthDate = value
	case "phone":
		full.Phone = value
	case "address":
		full.Address = value
	case "email":
		full.Email = value
	case "emergency_contact_name":
		full.EmergencyContactName = value
	case "emergency_contact_phone":
		full.EmergencyContactPhone = value
	default:
		return fmt.Errorf("%w: el campo %q no existe", ErrInvalidPatient, key)
	}
	return nil
}

// columnValue lee el valor de una columna administrativa de una ficha.
func columnValue(p Patient, key string) (string, bool) {
	switch key {
	case "full_name":
		return p.FullName, true
	case "document_type":
		return p.DocumentType, true
	case "document_number":
		return p.DocumentNumber, true
	case "birth_date":
		return p.BirthDate, true
	case "phone":
		return p.Phone, true
	case "address":
		return p.Address, true
	case "email":
		return p.Email, true
	case "emergency_contact_name":
		return p.EmergencyContactName, true
	case "emergency_contact_phone":
		return p.EmergencyContactPhone, true
	}
	return "", false
}

// copyValues copia el mapa de valores de campos configurables para no mutar el
// que vino de la ficha original.
func copyValues(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}
