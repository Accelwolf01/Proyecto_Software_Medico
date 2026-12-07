package documents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores de la constancia de entrega del aviso de privacidad.
var (
	// ErrInvalidDelivery indica datos inválidos de la constancia.
	ErrInvalidDelivery = errors.New("datos de la entrega inválidos")
	// ErrPrivacyNoticeNotPublished indica que el aviso de privacidad todavía no
	// tiene una versión publicada y, por lo tanto, no hay qué entregar.
	ErrPrivacyNoticeNotPublished = errors.New("el aviso de privacidad no tiene una versión publicada")
)

// PrivacyNoticeTypeCode es el código del tipo de documento del aviso de
// privacidad. Es el mismo que siembra la migración 0017.
const PrivacyNoticeTypeCode = "privacy_notice"

// Medios de entrega. El medio forma parte de la prueba, igual que en las
// autorizaciones de tratamiento de datos.
const (
	// DeliveryMediumPaper es una entrega en papel.
	DeliveryMediumPaper = "papel"
	// DeliveryMediumDigitalSigned es una entrega con firma digital.
	DeliveryMediumDigitalSigned = "digital_firmado"
	// DeliveryMediumOnScreen es una entrega en pantalla.
	DeliveryMediumOnScreen = "en_pantalla"
)

// validDeliveryMediums es el conjunto de medios admitidos.
var validDeliveryMediums = map[string]bool{
	DeliveryMediumPaper:         true,
	DeliveryMediumDigitalSigned: true,
	DeliveryMediumOnScreen:      true,
}

// Calidades en que se recibe el aviso.
const (
	// DeliveryRecipientTitular es el propio titular de los datos.
	DeliveryRecipientTitular = "titular"
	// DeliveryRecipientRepresentative es quien representa al titular.
	DeliveryRecipientRepresentative = "representante"
)

// validRecipientRelationships es el conjunto de calidades admitidas.
var validRecipientRelationships = map[string]bool{
	DeliveryRecipientTitular:        true,
	DeliveryRecipientRepresentative: true,
}

// Límites de los datos libres de la constancia.
const (
	maxRecipientNameRunes     = 200
	maxRecipientDocumentRunes = 80
	maxDeliveryNotesRunes     = 1000
)

// PrivacyNoticeDelivery es la constancia de que el aviso de privacidad se
// entregó. Guarda la versión y el cuerpo que se entregaron, además de a quién,
// cuándo, por quién y por qué medio.
//
// Es prueba legal: una vez registrada es inmutable y no se revoca. Si hubo un
// error, se registra otra entrega.
type PrivacyNoticeDelivery struct {
	ID                    int64
	PatientID             int64
	TemplateVersionID     int64
	TemplateVersion       int
	Title                 string
	Body                  string
	BodyHash              string
	RecipientName         string
	RecipientDocument     string
	RecipientRelationship string
	Medium                string
	Notes                 string
	DeliveredBy           int64
	DeliveredAt           time.Time
}

// PrivacyNoticeDeliveryInput reúne los datos que aporta quien entrega. La
// versión, el cuerpo y el momento los pone el servidor.
type PrivacyNoticeDeliveryInput struct {
	PatientID             int64
	RecipientName         string
	RecipientDocument     string
	RecipientRelationship string
	Medium                string
	Notes                 string
}

// DeliveryService registra y consulta las constancias de entrega del aviso de
// privacidad.
type DeliveryService struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewDeliveryService construye el servicio sobre la base dada. El auditor puede
// ser nil en pruebas de esquema, en cuyo caso no se registran eventos.
func NewDeliveryService(db *sql.DB, auditor permissions.Auditor) *DeliveryService {
	return &DeliveryService{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

// RecordPrivacyNoticeDelivery registra la entrega del aviso de privacidad
// vigente. Lee la versión publicada dentro de la misma transacción, congela su
// título, cuerpo y huella, y registra la constancia con el momento del servidor.
func (s *DeliveryService) RecordPrivacyNoticeDelivery(ctx context.Context, actorID int64, in PrivacyNoticeDeliveryInput) (PrivacyNoticeDelivery, error) {
	name := strings.TrimSpace(in.RecipientName)
	document := strings.TrimSpace(in.RecipientDocument)
	relationship := strings.TrimSpace(in.RecipientRelationship)
	medium := strings.TrimSpace(in.Medium)
	notes := strings.TrimSpace(in.Notes)

	if in.PatientID <= 0 {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: falta el paciente", ErrInvalidDelivery)
	}
	if name == "" {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: el nombre de quien recibe es obligatorio", ErrInvalidDelivery)
	}
	if utf8.RuneCountInString(name) > maxRecipientNameRunes {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: el nombre de quien recibe supera %d caracteres", ErrInvalidDelivery, maxRecipientNameRunes)
	}
	if utf8.RuneCountInString(document) > maxRecipientDocumentRunes {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: el documento de quien recibe supera %d caracteres", ErrInvalidDelivery, maxRecipientDocumentRunes)
	}
	if !validRecipientRelationships[relationship] {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: calidad desconocida %q", ErrInvalidDelivery, in.RecipientRelationship)
	}
	if !validDeliveryMediums[medium] {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: medio de entrega desconocido %q", ErrInvalidDelivery, in.Medium)
	}
	if utf8.RuneCountInString(notes) > maxDeliveryNotesRunes {
		return PrivacyNoticeDelivery{}, fmt.Errorf("%w: las notas superan %d caracteres", ErrInvalidDelivery, maxDeliveryNotesRunes)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PrivacyNoticeDelivery{}, fmt.Errorf("iniciar la transacción de la entrega: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requirePatientTx(ctx, tx, in.PatientID); err != nil {
		return PrivacyNoticeDelivery{}, err
	}
	version, err := currentPrivacyNoticeVersion(ctx, tx)
	if err != nil {
		return PrivacyNoticeDelivery{}, err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO privacy_notice_deliveries (patient_id, template_version_id, template_version, title, body, body_hash,
			recipient_name, recipient_document, recipient_relationship, medium, notes, delivered_by, delivered_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.PatientID, version.ID, version.Version, version.Title, version.Body, version.BodyHash,
		name, document, relationship, medium, notes, actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return PrivacyNoticeDelivery{}, fmt.Errorf("registrar la entrega del aviso: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return PrivacyNoticeDelivery{}, fmt.Errorf("obtener el id de la entrega: %w", err)
	}

	delivery := PrivacyNoticeDelivery{
		ID:                    id,
		PatientID:             in.PatientID,
		TemplateVersionID:     version.ID,
		TemplateVersion:       version.Version,
		Title:                 version.Title,
		Body:                  version.Body,
		BodyHash:              version.BodyHash,
		RecipientName:         name,
		RecipientDocument:     document,
		RecipientRelationship: relationship,
		Medium:                medium,
		Notes:                 notes,
		DeliveredBy:           actorID,
		DeliveredAt:           now,
	}
	if err := s.auditDelivery(ctx, tx, actorID, delivery); err != nil {
		return PrivacyNoticeDelivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return PrivacyNoticeDelivery{}, fmt.Errorf("confirmar la entrega: %w", err)
	}
	return delivery, nil
}

// PrivacyNoticeDeliveries devuelve las constancias de entrega del paciente, en
// orden cronológico.
func (s *DeliveryService) PrivacyNoticeDeliveries(ctx context.Context, patientID int64) ([]PrivacyNoticeDelivery, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, patient_id, template_version_id, template_version, title, body, body_hash,
		        recipient_name, recipient_document, recipient_relationship, medium, notes,
		        delivered_by, delivered_at
		 FROM privacy_notice_deliveries
		 WHERE patient_id = ?
		 ORDER BY delivered_at, id`, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las entregas del aviso: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PrivacyNoticeDelivery
	for rows.Next() {
		var (
			d           PrivacyNoticeDelivery
			deliveredAt string
		)
		if err := rows.Scan(&d.ID, &d.PatientID, &d.TemplateVersionID, &d.TemplateVersion, &d.Title, &d.Body, &d.BodyHash,
			&d.RecipientName, &d.RecipientDocument, &d.RecipientRelationship, &d.Medium, &d.Notes,
			&d.DeliveredBy, &deliveredAt); err != nil {
			return nil, fmt.Errorf("leer una entrega del aviso: %w", err)
		}
		d.DeliveredAt = parseTime(deliveredAt)
		out = append(out, d)
	}
	return out, rows.Err()
}

// privacyNoticeVersion es la versión vigente del aviso de privacidad.
type privacyNoticeVersion struct {
	ID       int64
	Version  int
	Title    string
	Body     string
	BodyHash string
}

// currentPrivacyNoticeVersion lee la versión publicada de mayor número del aviso
// de privacidad. No exige que el tipo esté activo: desactivar la emisión no
// borra la obligación de entregar el aviso.
func currentPrivacyNoticeVersion(ctx context.Context, q rowQueryer) (privacyNoticeVersion, error) {
	var (
		v   privacyNoticeVersion
		err error
	)
	row := q.QueryRowContext(ctx,
		`SELECT v.id, v.version, v.title, v.body, v.body_hash
		 FROM document_template_versions v
		 JOIN document_templates t ON t.id = v.template_id
		 WHERE t.type_code = ?
		 ORDER BY v.version DESC
		 LIMIT 1`, PrivacyNoticeTypeCode)
	if err = row.Scan(&v.ID, &v.Version, &v.Title, &v.Body, &v.BodyHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return privacyNoticeVersion{}, ErrPrivacyNoticeNotPublished
		}
		return privacyNoticeVersion{}, fmt.Errorf("consultar la versión vigente del aviso: %w", err)
	}
	return v, nil
}

// requirePatientTx verifica que exista el paciente antes de registrar la
// entrega.
func requirePatientTx(ctx context.Context, tx *sql.Tx, patientID int64) error {
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM patients WHERE id = ?", patientID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPatientNotFound
		}
		return fmt.Errorf("comprobar el paciente de la entrega: %w", err)
	}
	return nil
}

// rowQueryer es lo que comparten *sql.DB y *sql.Tx para leer una fila.
type rowQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *DeliveryService) auditDelivery(ctx context.Context, tx *sql.Tx, actorID int64, d PrivacyNoticeDelivery) error {
	if s.auditor == nil {
		return nil
	}
	details := map[string]any{
		"id":                     d.ID,
		"patient_id":             d.PatientID,
		"template_version":       d.TemplateVersion,
		"body_hash":              d.BodyHash,
		"recipient_relationship": d.RecipientRelationship,
		"medium":                 d.Medium,
		"delivered_by":           d.DeliveredBy,
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "patient.privacy_notice.deliver",
		EntityType: "privacy_notice_delivery",
		EntityID:   fmt.Sprintf("%d", d.ID),
		AfterHash:  audit.HashState(details),
		Details:    mustJSON(details),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la entrega: %w", err)
	}
	return nil
}
