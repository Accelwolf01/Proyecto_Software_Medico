// Package historycopy entrega al titular o a su representante una copia de la
// historia clínica, con constancia de qué se entregó, a quién, cuándo y por
// quién (Ley 1581 de 2012, art. 24.1).
//
// La copia es un archivo ZIP con dos partes: un PDF legible con los
// antecedentes, las alergias y las atenciones firmadas, y los adjuntos
// originales de esas atenciones. El PDF y el ZIP quedan direccionados por su
// huella SHA-256; la constancia guarda esa huella y la del contenido clínico,
// de modo que una alteración posterior se detecta al descargar.
//
// La copia nunca incluye borradores: la historia que se entrega es la firmada.
// Las aclaraciones viajan con su registro original, aunque el período pedido
// alcance solo a uno de los dos.
package historycopy

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores de la copia de la historia clínica.
var (
	// ErrInvalidInput indica datos inválidos de la solicitud.
	ErrInvalidInput = errors.New("datos de la copia inválidos")
	// ErrNoHistory indica que el alcance pedido no contiene atenciones firmadas.
	ErrNoHistory = errors.New("no hay atenciones firmadas en el alcance indicado")
	// ErrTooLarge indica que los adjuntos superan el tamaño máximo de una copia.
	ErrTooLarge = errors.New("la copia supera el tamaño máximo permitido")
	// ErrNotFound indica que no existe la constancia de entrega.
	ErrNotFound = errors.New("la entrega de la copia no existe")
	// ErrFileMismatch indica que el archivo entregado no coincide con su huella
	// o no está disponible.
	ErrFileMismatch = errors.New("el archivo de la copia no coincide con su huella")
)

// Alcances de la copia.
const (
	// ScopeTotal entrega toda la historia firmada del paciente.
	ScopeTotal = "total"
	// ScopePartial entrega las atenciones de un período.
	ScopePartial = "parcial"
)

// Medios de entrega.
const (
	// MediumElectronic es la entrega en formato electrónico, gratuita por ley.
	MediumElectronic = "electronico"
	// MediumPrinted es una entrega impresa, además de la electrónica.
	MediumPrinted = "impreso"
)

// Calidades del receptor.
const (
	// RecipientTitular es el propio titular de los datos.
	RecipientTitular = "titular"
	// RecipientRepresentative es quien representa al titular.
	RecipientRepresentative = "representante"
)

// Bases legales del acceso del causahabiente cuando el titular falleció.
const (
	LegalSpouse           = "conyuge"
	LegalPermanentPartner = "companero_permanente"
	LegalHeir             = "heredero"
	LegalFamily           = "familiar"
)

const (
	maxRecipientNameRunes     = 200
	maxRecipientDocumentRunes = 80
	maxNotesRunes             = 1000
	// maxCopyBytes acota el peso de los adjuntos de una sola copia. El límite es
	// alto (2 GiB) para no rechazar una historia legítima, pero evita intentar
	// armar en disco un archivo que el equipo no va a poder mover.
	maxCopyBytes int64 = 2 << 30
)

// validScopes, validMediums y validRecipients son los conjuntos admitidos por
// la base y por el servicio.
var (
	validScopes     = map[string]bool{ScopeTotal: true, ScopePartial: true}
	validMediums    = map[string]bool{MediumElectronic: true, MediumPrinted: true}
	validRecipients = map[string]bool{RecipientTitular: true, RecipientRepresentative: true}
	// validLegalBases son las calidades con las que un familiar o causahabiente
	// puede pedir la historia del titular fallecido (Ley 1581, art. 24, parágrafo).
	validLegalBases = map[string]bool{
		LegalSpouse: true, LegalPermanentPartner: true, LegalHeir: true, LegalFamily: true,
	}
)

// Delivery es la constancia de una copia entregada. Es inmutable.
type Delivery struct {
	ID                    int64
	PatientID             int64
	PatientName           string
	PatientDocument       string
	Scope                 string
	FromDate              string
	ToDate                string
	RecordCount           int
	AttachmentCount       int
	RecordsHash           string
	ContentSHA256         string
	ContentSize           int64
	RecipientName         string
	RecipientDocument     string
	RecipientRelationship string
	Medium                string
	Notes                 string
	LegalBasis            string
	DeliveredBy           int64
	DeliveredAt           time.Time
}

// Input reúne lo que aporta quien entrega. El nombre y el documento del
// paciente, el contenido y el momento los pone el servidor.
type Input struct {
	PatientID             int64
	Scope                 string
	FromDate              string
	ToDate                string
	RecipientName         string
	RecipientDocument     string
	RecipientRelationship string
	Medium                string
	Notes                 string
	LegalBasis            string
}

// Service arma la copia, la guarda y registra su constancia.
type Service struct {
	db          *sql.DB
	dir         string
	patients    *patients.Service
	clinical    *clinical.Service
	attachments *clinical.AttachmentService
	auditor     permissions.Auditor
	now         func() time.Time
	// loc es la zona del consultorio. El período se filtra por la fecha que el
	// usuario ve en la ficha, no por el día en UTC.
	loc *time.Location
}

// NewService construye el servicio. dir es el directorio de datos del servidor;
// las copias se guardan bajo dir/history-copies. El auditor puede ser nil en
// pruebas de esquema.
func NewService(db *sql.DB, dir string, patientsSvc *patients.Service, clinicalSvc *clinical.Service, attachments *clinical.AttachmentService, auditor permissions.Auditor) *Service {
	return &Service{
		db:          db,
		dir:         dir,
		patients:    patientsSvc,
		clinical:    clinicalSvc,
		attachments: attachments,
		auditor:     auditor,
		now:         func() time.Time { return time.Now().UTC() },
		loc:         time.Local,
	}
}

// Deliver arma la copia, la guarda y registra la constancia. La copia se genera
// fuera de la transacción porque puede incluir adjuntos pesados; la constancia
// solo se confirma si el archivo quedó escrito y su huella es la registrada.
func (s *Service) Deliver(ctx context.Context, actorID int64, in Input) (Delivery, error) {
	clean, err := normalize(in)
	if err != nil {
		return Delivery{}, err
	}
	if s.patients == nil || s.clinical == nil || s.attachments == nil {
		return Delivery{}, errors.New("la historia clínica no está disponible")
	}

	patient, err := s.patients.Get(ctx, clean.PatientID)
	if err != nil {
		return Delivery{}, err
	}
	if clean.LegalBasis != "" && !patient.Deceased() {
		return Delivery{}, fmt.Errorf("%w: la base legal de causahabiente exige que el titular esté marcado como fallecido", ErrInvalidInput)
	}
	timeline, err := s.clinical.TimelineForPatient(ctx, clean.PatientID)
	if err != nil {
		return Delivery{}, fmt.Errorf("leer la historia clínica: %w", err)
	}
	records := selectRecords(timeline, clean.Scope, clean.FromDate, clean.ToDate, s.loc)
	if len(records) == 0 {
		return Delivery{}, ErrNoHistory
	}

	var allergies []patients.Allergy
	var antecedents []patients.HistoryEntry
	if clean.Scope == ScopeTotal {
		allergies, err = s.patients.AllergiesForPatient(ctx, clean.PatientID)
		if err != nil {
			return Delivery{}, fmt.Errorf("leer las alergias: %w", err)
		}
		antecedents, err = s.patients.HistoryForPatient(ctx, clean.PatientID)
		if err != nil {
			return Delivery{}, fmt.Errorf("leer los antecedentes: %w", err)
		}
	} else {
		// En una copia parcial se entrega el estado vigente: los antecedentes y
		// alergias resueltos antes del período no forman parte de la atención
		// solicitada.
		allergies, err = s.patients.CurrentAllergies(ctx, clean.PatientID)
		if err != nil {
			return Delivery{}, fmt.Errorf("leer las alergias vigentes: %w", err)
		}
		antecedents, err = s.patients.CurrentHistory(ctx, clean.PatientID)
		if err != nil {
			return Delivery{}, fmt.Errorf("leer los antecedentes vigentes: %w", err)
		}
	}

	included := make(map[int64]bool, len(records))
	for _, record := range records {
		included[record.ID] = true
	}
	allAttachments, err := s.attachments.AttachmentsForPatient(ctx, clean.PatientID)
	if err != nil {
		return Delivery{}, fmt.Errorf("leer los adjuntos: %w", err)
	}
	attachments := make([]clinical.Attachment, 0, len(allAttachments))
	var attachmentBytes int64
	for _, attachment := range allAttachments {
		if !included[attachment.RecordID] {
			continue
		}
		attachments = append(attachments, attachment)
		attachmentBytes += attachment.SizeBytes
	}
	if attachmentBytes > maxCopyBytes {
		return Delivery{}, ErrTooLarge
	}

	names, deliveredByName, err := s.peopleNames(ctx, records, actorID)
	if err != nil {
		return Delivery{}, err
	}

	hash := recordsHash(records, attachments)
	generatedAt := s.now()
	pdf, err := renderHistoryPDF(historyPDF{
		PatientName:       patient.FullName,
		PatientDocument:   patientDocument(patient),
		BirthDate:         patient.BirthDate,
		Scope:             clean.Scope,
		FromDate:          clean.FromDate,
		ToDate:            clean.ToDate,
		GeneratedAt:       generatedAt,
		DeliveredByName:   deliveredByName,
		RecipientName:     clean.RecipientName,
		RecipientRelation: clean.RecipientRelationship,
		LegalBasis:        clean.LegalBasis,
		Medium:            clean.Medium,
		Records:           records,
		Allergies:         allergies,
		Antecedents:       antecedents,
		Attachments:       attachments,
		ProfessionalNames: names,
		RecordsHash:       hash,
	})
	if err != nil {
		return Delivery{}, fmt.Errorf("generar el PDF de la copia: %w", err)
	}

	sha, size, path, created, err := s.writeArchive(ctx, generatedAt, pdf, attachments)
	if err != nil {
		return Delivery{}, err
	}
	committed := false
	defer func() {
		if created && !committed {
			_ = os.Remove(path)
		}
	}()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, fmt.Errorf("iniciar la transacción de la copia: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO history_deliveries
		     (patient_id, patient_name, patient_document, scope, from_date, to_date,
		      record_count, attachment_count, records_hash, content_sha256, content_size,
		      recipient_name, recipient_document, recipient_relationship, medium, notes, legal_basis,
		      delivered_by, delivered_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		clean.PatientID, patient.FullName, patientDocument(patient), clean.Scope,
		clean.FromDate, clean.ToDate, len(records), len(attachments), hash, sha, size,
		clean.RecipientName, clean.RecipientDocument, clean.RecipientRelationship,
		clean.Medium, clean.Notes, clean.LegalBasis, actorID, generatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return Delivery{}, fmt.Errorf("registrar la copia entregada: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Delivery{}, fmt.Errorf("obtener el id de la copia: %w", err)
	}

	delivery := Delivery{
		ID:                    id,
		PatientID:             clean.PatientID,
		PatientName:           patient.FullName,
		PatientDocument:       patientDocument(patient),
		Scope:                 clean.Scope,
		FromDate:              clean.FromDate,
		ToDate:                clean.ToDate,
		RecordCount:           len(records),
		AttachmentCount:       len(attachments),
		RecordsHash:           hash,
		ContentSHA256:         sha,
		ContentSize:           size,
		RecipientName:         clean.RecipientName,
		RecipientDocument:     clean.RecipientDocument,
		RecipientRelationship: clean.RecipientRelationship,
		Medium:                clean.Medium,
		Notes:                 clean.Notes,
		LegalBasis:            clean.LegalBasis,
		DeliveredBy:           actorID,
		DeliveredAt:           generatedAt,
	}
	if err := s.auditDelivery(ctx, tx, actorID, delivery); err != nil {
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, fmt.Errorf("confirmar la copia entregada: %w", err)
	}
	committed = true
	return delivery, nil
}

// Deliveries devuelve las constancias del paciente, en orden cronológico.
func (s *Service) Deliveries(ctx context.Context, patientID int64) ([]Delivery, error) {
	if patientID <= 0 {
		return nil, fmt.Errorf("%w: falta el paciente", ErrInvalidInput)
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+deliveryColumns+" FROM history_deliveries WHERE patient_id = ? ORDER BY delivered_at, id", patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las copias entregadas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Delivery
	for rows.Next() {
		delivery, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, delivery)
	}
	return out, rows.Err()
}

// Get devuelve una constancia por su identificador.
func (s *Service) Get(ctx context.Context, id int64) (Delivery, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+deliveryColumns+" FROM history_deliveries WHERE id = ?", id)
	delivery, err := scanDelivery(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, ErrNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("leer la copia entregada: %w", err)
	}
	return delivery, nil
}

// OpenFile devuelve la constancia y un archivo abierto sobre el ZIP entregado.
// Antes de entregarlo recalcula su huella en streaming: una copia alterada por
// fuera de la aplicación no se sirve. El llamador debe cerrar el archivo.
func (s *Service) OpenFile(ctx context.Context, id int64) (Delivery, *os.File, int64, error) {
	delivery, err := s.Get(ctx, id)
	if err != nil {
		return Delivery{}, nil, 0, err
	}
	file, err := os.Open(s.archivePath(delivery.ContentSHA256))
	if err != nil {
		return Delivery{}, nil, 0, fmt.Errorf("%w: %v", ErrFileMismatch, err)
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		_ = file.Close()
		return Delivery{}, nil, 0, fmt.Errorf("%w: %v", ErrFileMismatch, err)
	}
	if !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), delivery.ContentSHA256) {
		_ = file.Close()
		return Delivery{}, nil, 0, ErrFileMismatch
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return Delivery{}, nil, 0, fmt.Errorf("%w: %v", ErrFileMismatch, err)
	}
	return delivery, file, delivery.ContentSize, nil
}

// --- selección y huellas ---

// selectRecords deja solo los registros firmados del alcance y completa los
// pares original/aclaración. Una aclaración sin su original (o al revés) sería
// una copia incompleta y difícil de leer.
func selectRecords(all []clinical.Record, scope, from, to string, loc *time.Location) []clinical.Record {
	if loc == nil {
		loc = time.Local
	}
	included := make(map[int64]clinical.Record)
	for _, record := range all {
		if !record.Signed() {
			continue
		}
		if scope == ScopeTotal {
			included[record.ID] = record
			continue
		}
		day := record.CreatedAt.In(loc).Format("2006-01-02")
		if day >= from && day <= to {
			included[record.ID] = record
		}
	}

	// Cerrar los pares: si entró una aclaración, entra su original; si entró un
	// original, entran sus aclaraciones firmadas.
	for changed := true; changed; {
		changed = false
		for _, record := range all {
			if !record.Signed() {
				continue
			}
			if _, ok := included[record.ID]; ok {
				if record.Kind == clinical.KindCorrection && record.CorrectsRecordID > 0 {
					if _, parentIn := included[record.CorrectsRecordID]; !parentIn {
						for _, parent := range all {
							if parent.ID == record.CorrectsRecordID && parent.Signed() {
								included[parent.ID] = parent
								changed = true
								break
							}
						}
					}
				}
				continue
			}
			if record.Kind == clinical.KindCorrection && record.CorrectsRecordID > 0 {
				if _, parentIn := included[record.CorrectsRecordID]; parentIn {
					included[record.ID] = record
					changed = true
				}
			}
		}
	}

	out := make([]clinical.Record, 0, len(included))
	for _, record := range all {
		if _, ok := included[record.ID]; ok {
			out = append(out, record)
		}
	}
	return out
}

// recordsHash sella la lista de registros y adjuntos que viajan en la copia.
// No incluye el PDF ni el ZIP: eso lo sella content_sha256.
func recordsHash(records []clinical.Record, attachments []clinical.Attachment) string {
	sum := sha256.New()
	for _, record := range records {
		fmt.Fprintf(sum, "%d|%s|%d|%s|%s\n",
			record.ID, record.Kind, record.ProfessionalID, record.EntryHash,
			record.CreatedAt.UTC().Format(time.RFC3339Nano))
	}
	for _, attachment := range attachments {
		fmt.Fprintf(sum, "adjunto|%d|%d|%s|%d\n",
			attachment.ID, attachment.RecordID, attachment.SHA256, attachment.SizeBytes)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// --- archivo ---

// writeArchive escribe el ZIP en un temporal y lo renombra a su huella. Si el
// contenido ya existe, lo reutiliza: dos copias idénticas comparten un archivo.
func (s *Service) writeArchive(ctx context.Context, generatedAt time.Time, pdf []byte, attachments []clinical.Attachment) (string, int64, string, bool, error) {
	dir := s.archiveDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, "", false, fmt.Errorf("crear el directorio de las copias: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "*.tmp")
	if err != nil {
		return "", 0, "", false, fmt.Errorf("crear el archivo temporal de la copia: %w", err)
	}
	tmpName := tmp.Name()
	kept := false
	defer func() {
		if !kept {
			_ = os.Remove(tmpName)
		}
	}()

	sum := sha256.New()
	archive := zip.NewWriter(io.MultiWriter(tmp, sum))
	closed := false
	defer func() {
		if !closed {
			_ = archive.Close()
		}
	}()

	entry, err := archive.CreateHeader(&zip.FileHeader{
		Name:     "historia-clinica.pdf",
		Method:   zip.Deflate,
		Modified: generatedAt,
	})
	if err != nil {
		_ = tmp.Close()
		return "", 0, "", false, fmt.Errorf("agregar el PDF a la copia: %w", err)
	}
	if _, err := entry.Write(pdf); err != nil {
		_ = tmp.Close()
		return "", 0, "", false, fmt.Errorf("escribir el PDF en la copia: %w", err)
	}

	for _, attachment := range attachments {
		_, reader, err := s.attachments.Open(ctx, attachment.ID)
		if err != nil {
			_ = tmp.Close()
			return "", 0, "", false, fmt.Errorf("abrir el adjunto %d: %w", attachment.ID, err)
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{
			Name:     "adjuntos/" + archiveName(attachment),
			Method:   zip.Store, // ya está comprimido o es una imagen: no se recomprime.
			Modified: attachment.CreatedAt,
		})
		if err == nil {
			_, err = io.Copy(entry, reader)
		}
		_ = reader.Close()
		if err != nil {
			_ = tmp.Close()
			return "", 0, "", false, fmt.Errorf("copiar el adjunto %d: %w", attachment.ID, err)
		}
	}

	if err := archive.Close(); err != nil {
		_ = tmp.Close()
		return "", 0, "", false, fmt.Errorf("cerrar la copia: %w", err)
	}
	closed = true
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", 0, "", false, fmt.Errorf("sincronizar la copia: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", 0, "", false, fmt.Errorf("cerrar el archivo temporal de la copia: %w", err)
	}

	sha := hex.EncodeToString(sum.Sum(nil))
	path := s.archivePath(sha)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", 0, "", false, fmt.Errorf("crear el subdirectorio de la copia: %w", err)
	}
	if info, statErr := os.Stat(path); statErr == nil {
		return sha, info.Size(), path, false, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", 0, "", false, fmt.Errorf("comprobar la copia: %w", statErr)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if info, statErr := os.Stat(path); statErr == nil {
			return sha, info.Size(), path, false, nil
		}
		return "", 0, "", false, fmt.Errorf("guardar la copia: %w", err)
	}
	kept = true
	info, err := os.Stat(path)
	if err != nil {
		return "", 0, "", false, fmt.Errorf("leer el tamaño de la copia: %w", err)
	}
	return sha, info.Size(), path, true, nil
}

// archiveDir es el directorio raíz de las copias entregadas.
func (s *Service) archiveDir() string {
	return filepath.Join(s.dir, "history-copies")
}

// archivePath arma la ruta del ZIP: los dos primeros caracteres de la huella
// como subdirectorio, igual que los demás almacenes.
func (s *Service) archivePath(sha string) string {
	prefix := sha
	if len(prefix) > 2 {
		prefix = prefix[:2]
	}
	return filepath.Join(s.archiveDir(), prefix, sha+".zip")
}

// unsafeName reemplaza lo que no puede ir en un nombre de archivo dentro del ZIP.
var unsafeName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

// archiveName arma el nombre interno del adjunto. El id adelante evita que dos
// archivos con el mismo nombre se pisen.
func archiveName(attachment clinical.Attachment) string {
	name := strings.TrimSpace(unsafeName.ReplaceAllString(attachment.Filename, "_"))
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "adjunto"
	}
	runes := []rune(name)
	if len(runes) > 100 {
		name = string(runes[:100])
	}
	return fmt.Sprintf("%04d-%s", attachment.ID, name)
}

// --- auxiliares ---

const deliveryColumns = `id, patient_id, patient_name, patient_document, scope, from_date, to_date,
	record_count, attachment_count, records_hash, content_sha256, content_size,
	recipient_name, recipient_document, recipient_relationship, medium, notes, legal_basis,
	delivered_by, delivered_at`

func scanDelivery(row interface{ Scan(dest ...any) error }) (Delivery, error) {
	var (
		delivery    Delivery
		deliveredAt string
	)
	if err := row.Scan(&delivery.ID, &delivery.PatientID, &delivery.PatientName, &delivery.PatientDocument,
		&delivery.Scope, &delivery.FromDate, &delivery.ToDate, &delivery.RecordCount,
		&delivery.AttachmentCount, &delivery.RecordsHash, &delivery.ContentSHA256,
		&delivery.ContentSize, &delivery.RecipientName, &delivery.RecipientDocument,
		&delivery.RecipientRelationship, &delivery.Medium, &delivery.Notes, &delivery.LegalBasis,
		&delivery.DeliveredBy, &deliveredAt); err != nil {
		return Delivery{}, err
	}
	delivery.DeliveredAt = parseTime(deliveredAt)
	return delivery, nil
}

func parseTime(value string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	return time.Time{}
}

// normalize valida y recorta la entrada.
func normalize(in Input) (Input, error) {
	in.Scope = strings.TrimSpace(in.Scope)
	in.FromDate = strings.TrimSpace(in.FromDate)
	in.ToDate = strings.TrimSpace(in.ToDate)
	in.RecipientName = strings.TrimSpace(in.RecipientName)
	in.RecipientDocument = strings.TrimSpace(in.RecipientDocument)
	in.RecipientRelationship = strings.TrimSpace(in.RecipientRelationship)
	in.Medium = strings.TrimSpace(in.Medium)
	in.Notes = strings.TrimSpace(in.Notes)
	in.LegalBasis = strings.TrimSpace(in.LegalBasis)

	if in.PatientID <= 0 {
		return Input{}, fmt.Errorf("%w: falta el paciente", ErrInvalidInput)
	}
	if !validScopes[in.Scope] {
		return Input{}, fmt.Errorf("%w: alcance desconocido %q", ErrInvalidInput, in.Scope)
	}
	if in.Scope == ScopeTotal {
		in.FromDate, in.ToDate = "", ""
	} else {
		from, err := time.Parse("2006-01-02", in.FromDate)
		if err != nil {
			return Input{}, fmt.Errorf("%w: la fecha inicial debe ser AAAA-MM-DD", ErrInvalidInput)
		}
		to, err := time.Parse("2006-01-02", in.ToDate)
		if err != nil {
			return Input{}, fmt.Errorf("%w: la fecha final debe ser AAAA-MM-DD", ErrInvalidInput)
		}
		if from.After(to) {
			return Input{}, fmt.Errorf("%w: la fecha inicial no puede ser posterior a la final", ErrInvalidInput)
		}
	}
	if in.RecipientName == "" {
		return Input{}, fmt.Errorf("%w: el nombre de quien recibe es obligatorio", ErrInvalidInput)
	}
	if utf8.RuneCountInString(in.RecipientName) > maxRecipientNameRunes {
		return Input{}, fmt.Errorf("%w: el nombre de quien recibe supera %d caracteres", ErrInvalidInput, maxRecipientNameRunes)
	}
	if utf8.RuneCountInString(in.RecipientDocument) > maxRecipientDocumentRunes {
		return Input{}, fmt.Errorf("%w: el documento de quien recibe supera %d caracteres", ErrInvalidInput, maxRecipientDocumentRunes)
	}
	if !validRecipients[in.RecipientRelationship] {
		return Input{}, fmt.Errorf("%w: calidad desconocida %q", ErrInvalidInput, in.RecipientRelationship)
	}
	if !validMediums[in.Medium] {
		return Input{}, fmt.Errorf("%w: medio de entrega desconocido %q", ErrInvalidInput, in.Medium)
	}
	if utf8.RuneCountInString(in.Notes) > maxNotesRunes {
		return Input{}, fmt.Errorf("%w: las notas superan %d caracteres", ErrInvalidInput, maxNotesRunes)
	}
	if in.LegalBasis != "" {
		if !validLegalBases[in.LegalBasis] {
			return Input{}, fmt.Errorf("%w: base legal desconocida %q", ErrInvalidInput, in.LegalBasis)
		}
		if in.RecipientRelationship != RecipientRepresentative {
			return Input{}, fmt.Errorf("%w: el causahabiente accede como representante", ErrInvalidInput)
		}
	}
	return in, nil
}

// patientDocument arma el documento legible del paciente.
func patientDocument(p patients.Patient) string {
	return strings.TrimSpace(strings.TrimSpace(p.DocumentType) + " " + strings.TrimSpace(p.DocumentNumber))
}

// peopleNames resuelve el nombre del profesional de cada atención y el de quien
// entrega la copia. Un nombre faltante no bloquea la entrega: el PDF muestra el
// id en su lugar.
func (s *Service) peopleNames(ctx context.Context, records []clinical.Record, actorID int64) (map[int64]string, string, error) {
	names := make(map[int64]string, len(records))
	seen := map[int64]bool{}
	ids := make([]int64, 0, len(records)+1)
	for _, record := range records {
		if record.ProfessionalID > 0 && !seen[record.ProfessionalID] {
			seen[record.ProfessionalID] = true
			ids = append(ids, record.ProfessionalID)
		}
	}
	if actorID > 0 && !seen[actorID] {
		seen[actorID] = true
		ids = append(ids, actorID)
	}
	if len(ids) == 0 {
		return names, "", nil
	}

	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, full_name FROM users WHERE id IN ("+placeholders(len(ids))+")", args...)
	if err != nil {
		return nil, "", fmt.Errorf("consultar los nombres de los profesionales: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, "", fmt.Errorf("leer un nombre de profesional: %w", err)
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("leer los nombres de los profesionales: %w", err)
	}
	return names, names[actorID], nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (s *Service) auditDelivery(ctx context.Context, tx *sql.Tx, actorID int64, d Delivery) error {
	if s.auditor == nil {
		return nil
	}
	details := map[string]any{
		"id":                     d.ID,
		"patient_id":             d.PatientID,
		"scope":                  d.Scope,
		"from_date":              d.FromDate,
		"to_date":                d.ToDate,
		"record_count":           d.RecordCount,
		"attachment_count":       d.AttachmentCount,
		"records_hash":           d.RecordsHash,
		"content_sha256":         d.ContentSHA256,
		"recipient_relationship": d.RecipientRelationship,
		"legal_basis":            d.LegalBasis,
		"medium":                 d.Medium,
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "patient.clinical_history.deliver",
		EntityType: "history_delivery",
		EntityID:   fmt.Sprintf("%d", d.ID),
		AfterHash:  audit.HashState(details),
		Details:    mustJSON(details),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la copia: %w", err)
	}
	return nil
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}
