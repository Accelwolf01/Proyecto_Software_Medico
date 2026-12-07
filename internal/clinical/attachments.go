package clinical

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores de los adjuntos de la atención.
var (
	// ErrAttachmentNotFound indica que no existe un adjunto con ese identificador.
	ErrAttachmentNotFound = errors.New("el adjunto no existe")
	// ErrUnknownRecord indica que la atención a la que se quiere adjuntar no existe.
	ErrUnknownRecord = errors.New("el registro clínico no existe")
	// ErrAttachmentTooLarge indica que el contenido supera el tope permitido.
	ErrAttachmentTooLarge = errors.New("el adjunto supera el tamaño máximo permitido")
	// ErrEmptyAttachment indica que el contenido del adjunto está vacío.
	ErrEmptyAttachment = errors.New("el adjunto está vacío")
	// ErrInvalidAttachment indica datos inválidos del adjunto.
	ErrInvalidAttachment = errors.New("datos del adjunto inválidos")
)

const (
	// maxAttachmentBytes es el tope de un adjunto: 25 MiB.
	maxAttachmentBytes int64 = 25 << 20
	// defaultMediaType se usa cuando el cliente no informa el tipo de contenido.
	defaultMediaType = "application/octet-stream"

	// maxImageDimension es el lado máximo permitido para imágenes (px).
	// Fotos de celular modernas pueden ser 4000x3000+; 3000px basta para uso clínico
	// y reduce drásticamente el tamaño (un 4000x3000 JPEG ~3MB → 3000x2250 ~1.2MB).
	maxImageDimension = 3000
	// jpegQuality es la calidad de compresión JPEG (1-100). 85 es buen equilibrio.
	jpegQuality = 85
)

// Attachment es un archivo adjunto a una atención: resultados de laboratorio,
// imágenes o fotografías clínicas.
//
// Es parte de la historia clínica: se guarda una sola vez y es inmutable. El
// contenido vive en disco, direccionado por su SHA-256, de modo que dos altas del
// mismo contenido comparten un único archivo y cada una conserva sus metadatos.
type Attachment struct {
	ID         int64
	RecordID   int64
	PatientID  int64
	Filename   string
	MediaType  string
	SizeBytes  int64
	SHA256     string
	UploadedBy int64
	CreatedAt  time.Time
	// IssuedDocumentID vincula el adjunto con un documento emitido; cero cuando
	// el archivo se subió a mano.
	IssuedDocumentID int64
}

// AttachmentService administra los adjuntos de la historia clínica. Es un
// servicio aparte para no alterar clinical.Service ni su constructor.
type AttachmentService struct {
	db      *sql.DB
	dir     string
	auditor permissions.Auditor
	now     func() time.Time
}

// NewAttachmentService construye el servicio sobre la base dada y guarda los
// archivos bajo dir. El auditor puede ser nil en pruebas de esquema, en cuyo caso
// no se registran eventos.
func NewAttachmentService(db *sql.DB, dir string, auditor permissions.Auditor) *AttachmentService {
	return &AttachmentService{db: db, dir: dir, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const attachmentColumns = `id, record_id, patient_id, filename, media_type, size_bytes, sha256, uploaded_by, created_at, issued_document_id`

// Attach registra un adjunto de la atención. Valida que la atención exista, lee
// el contenido una sola vez, lo guarda en disco direccionado por su SHA-256 y
// asienta los metadatos y la auditoría en una misma transacción.
func (s *AttachmentService) Attach(ctx context.Context, actorID, recordID int64, filename, mediaType string, r io.Reader) (Attachment, error) {
	filename = strings.TrimSpace(filename)
	if recordID <= 0 {
		return Attachment{}, fmt.Errorf("%w: falta la atención", ErrInvalidAttachment)
	}
	if filename == "" {
		return Attachment{}, fmt.Errorf("%w: el nombre del archivo es obligatorio", ErrInvalidAttachment)
	}
	if r == nil {
		return Attachment{}, fmt.Errorf("%w: falta el contenido del archivo", ErrInvalidAttachment)
	}

	// El adjunto cuelga de una atención existente y hereda su paciente, para que
	// no pueda quedar ligado a un paciente distinto del de la historia.
	var patientID int64
	err := s.db.QueryRowContext(ctx, "SELECT patient_id FROM clinical_records WHERE id = ?", recordID).Scan(&patientID)
	if errors.Is(err, sql.ErrNoRows) {
		return Attachment{}, ErrUnknownRecord
	}
	if err != nil {
		return Attachment{}, fmt.Errorf("consultar la atención del adjunto: %w", err)
	}

	// Se lee como máximo un byte de más que el tope: alcanza para distinguir un
	// archivo justo en el límite de uno que lo supera, sin cargar de más.
	content, err := io.ReadAll(io.LimitReader(r, maxAttachmentBytes+1))
	if err != nil {
		return Attachment{}, fmt.Errorf("leer el contenido del adjunto: %w", err)
	}
	if len(content) == 0 {
		return Attachment{}, ErrEmptyAttachment
	}
	if int64(len(content)) > maxAttachmentBytes {
		return Attachment{}, ErrAttachmentTooLarge
	}

	// Procesar imagen: redimensionar y comprimir si es JPEG/PNG y supera dimensiones.
	content, mediaType = processImageIfNeeded(content, filename, mediaType)

	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	if err := s.writeContent(sha, content); err != nil {
		return Attachment{}, err
	}

	mediaType = strings.TrimSpace(mediaType)
	if mediaType == "" {
		mediaType = defaultMediaType
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, fmt.Errorf("iniciar la transacción del adjunto: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO record_attachments
			(record_id, patient_id, filename, media_type, size_bytes, sha256, uploaded_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		recordID, patientID, filename, mediaType, int64(len(content)), sha, actorID, stamp(now))
	if err != nil {
		if isForeignKeyViolation(err) {
			return Attachment{}, ErrUnknownRecord
		}
		return Attachment{}, fmt.Errorf("registrar el adjunto: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Attachment{}, fmt.Errorf("obtener el id del adjunto: %w", err)
	}

	attachment := Attachment{
		ID: id, RecordID: recordID, PatientID: patientID, Filename: filename,
		MediaType: mediaType, SizeBytes: int64(len(content)), SHA256: sha,
		UploadedBy: actorID, CreatedAt: now,
	}
	if err := s.audit(ctx, tx, actorID, "record.attachment.add", id, attachment); err != nil {
		return Attachment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Attachment{}, fmt.Errorf("confirmar el adjunto: %w", err)
	}
	return attachment, nil
}

// AttachDocumentTx registra un documento emitido como adjunto de una atención.
// La transacción la abre el emisor: el documento y su adjunto nacen juntos o no
// nacen. El PDF se copia al almacén de la historia clínica para que la historia
// siga completa por sí sola; el vínculo con el documento queda explícito.
func (s *AttachmentService) AttachDocumentTx(ctx context.Context, tx *sql.Tx, actorID, recordID, documentID int64, filename string, content []byte) error {
	filename = strings.TrimSpace(filename)
	if tx == nil {
		return fmt.Errorf("%w: falta la transacción", ErrInvalidAttachment)
	}
	if recordID <= 0 {
		return fmt.Errorf("%w: falta la atención", ErrInvalidAttachment)
	}
	if documentID <= 0 {
		return fmt.Errorf("%w: falta el documento emitido", ErrInvalidAttachment)
	}
	if filename == "" {
		return fmt.Errorf("%w: el nombre del archivo es obligatorio", ErrInvalidAttachment)
	}
	if len(content) == 0 {
		return ErrEmptyAttachment
	}
	if int64(len(content)) > maxAttachmentBytes {
		return ErrAttachmentTooLarge
	}

	var patientID int64
	err := tx.QueryRowContext(ctx, "SELECT patient_id FROM clinical_records WHERE id = ?", recordID).Scan(&patientID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnknownRecord
	}
	if err != nil {
		return fmt.Errorf("consultar la atención del documento: %w", err)
	}

	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	if err := s.writeContent(sha, content); err != nil {
		return err
	}

	now := s.now()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO record_attachments
			(record_id, patient_id, filename, media_type, size_bytes, sha256, uploaded_by, created_at, issued_document_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		recordID, patientID, filename, "application/pdf", int64(len(content)), sha, actorID, stamp(now), documentID)
	if err != nil {
		if isForeignKeyViolation(err) {
			return ErrUnknownRecord
		}
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return fmt.Errorf("%w: el documento ya está adjunto a una atención", ErrInvalidAttachment)
		}
		return fmt.Errorf("registrar el documento adjunto: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("obtener el id del documento adjunto: %w", err)
	}

	attachment := Attachment{
		ID: id, RecordID: recordID, PatientID: patientID, Filename: filename,
		MediaType: "application/pdf", SizeBytes: int64(len(content)), SHA256: sha,
		UploadedBy: actorID, CreatedAt: now, IssuedDocumentID: documentID,
	}
	return s.audit(ctx, tx, actorID, "record.attachment.add", id, attachment)
}

// AttachmentsForRecord devuelve los adjuntos de una atención en orden de alta.
func (s *AttachmentService) AttachmentsForRecord(ctx context.Context, recordID int64) ([]Attachment, error) {
	return s.queryAttachments(ctx,
		"SELECT "+attachmentColumns+" FROM record_attachments WHERE record_id = ? ORDER BY created_at, id", recordID)
}

// AttachmentsForPatient devuelve todos los adjuntos de la historia de un
// paciente. La copia de la historia clínica lo usa para armar el archivo sin
// consultar atención por atención.
func (s *AttachmentService) AttachmentsForPatient(ctx context.Context, patientID int64) ([]Attachment, error) {
	return s.queryAttachments(ctx,
		"SELECT "+attachmentColumns+" FROM record_attachments WHERE patient_id = ? ORDER BY created_at, id", patientID)
}

func (s *AttachmentService) queryAttachments(ctx context.Context, query string, args ...any) ([]Attachment, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar los adjuntos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Attachment
	for rows.Next() {
		attachment, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, attachment)
	}
	return out, rows.Err()
}

// AttachmentByID devuelve un adjunto por su identificador.
func (s *AttachmentService) AttachmentByID(ctx context.Context, id int64) (Attachment, error) {
	return s.attachment(ctx, id)
}

// Open devuelve los metadatos del adjunto y un lector abierto sobre su archivo.
// El llamador debe cerrar el lector.
func (s *AttachmentService) Open(ctx context.Context, id int64) (Attachment, io.ReadCloser, error) {
	attachment, err := s.attachment(ctx, id)
	if err != nil {
		return Attachment{}, nil, err
	}
	file, err := os.Open(s.storagePath(attachment.SHA256))
	if err != nil {
		return Attachment{}, nil, fmt.Errorf("abrir el archivo del adjunto: %w", err)
	}
	return attachment, file, nil
}

func (s *AttachmentService) attachment(ctx context.Context, id int64) (Attachment, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+attachmentColumns+" FROM record_attachments WHERE id = ?", id)
	if err != nil {
		return Attachment{}, fmt.Errorf("consultar el adjunto: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Attachment{}, err
		}
		return Attachment{}, ErrAttachmentNotFound
	}
	return scanAttachment(rows)
}

func scanAttachment(row interface{ Scan(dest ...any) error }) (Attachment, error) {
	var (
		attachment Attachment
		createdAt  string
		documentID sql.NullInt64
	)
	if err := row.Scan(&attachment.ID, &attachment.RecordID, &attachment.PatientID,
		&attachment.Filename, &attachment.MediaType, &attachment.SizeBytes,
		&attachment.SHA256, &attachment.UploadedBy, &createdAt, &documentID); err != nil {
		return Attachment{}, fmt.Errorf("leer un adjunto: %w", err)
	}
	attachment.CreatedAt = parseTime(createdAt)
	if documentID.Valid {
		attachment.IssuedDocumentID = documentID.Int64
	}
	return attachment, nil
}

func attachmentState(a Attachment) string {
	return fmt.Sprintf(`{"id":%d,"record_id":%d,"patient_id":%d,"filename":%q,"media_type":%q,"size_bytes":%d,"sha256":%q,"uploaded_by":%d,"issued_document_id":%d}`,
		a.ID, a.RecordID, a.PatientID, a.Filename, a.MediaType, a.SizeBytes, a.SHA256, a.UploadedBy, a.IssuedDocumentID)
}

// storagePath arma la ruta del contenido: los dos primeros caracteres del hash
// como subdirectorio, para no acumular todos los archivos en una sola carpeta.
func (s *AttachmentService) storagePath(sha string) string {
	prefix := sha
	if len(prefix) > 2 {
		prefix = prefix[:2]
	}
	return filepath.Join(s.dir, "attachments", prefix, sha)
}

// writeContent guarda el contenido de forma atómica: escribe un temporal en el
// mismo directorio y lo renombra al destino. Si el archivo ya existe se conserva
// el existente (deduplicación por contenido) y se descarta el temporal.
func (s *AttachmentService) writeContent(sha string, content []byte) error {
	path := s.storagePath(sha)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("comprobar el archivo del adjunto: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("crear el directorio del adjunto: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "*.tmp")
	if err != nil {
		return fmt.Errorf("crear el archivo temporal del adjunto: %w", err)
	}
	tmpName := tmp.Name()
	// Mientras no se confirme el renombre, el temporal no debe quedar en disco.
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("escribir el archivo temporal del adjunto: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sincronizar el archivo temporal del adjunto: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cerrar el archivo temporal del adjunto: %w", err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		// Otra alta pudo ganar la carrera entre la comprobación y el renombre: si
		// el destino ya existe, se conserva el archivo existente.
		if _, statErr := os.Stat(path); statErr == nil {
			return nil
		}
		return fmt.Errorf("guardar el archivo del adjunto: %w", err)
	}
	committed = true
	return nil
}

func (s *AttachmentService) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, attachment Attachment) error {
	if s.auditor == nil {
		return nil
	}
	state := attachmentState(attachment)
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "record_attachment",
		EntityID:   fmt.Sprintf("%d", id),
		AfterHash:  audit.HashState(state),
		Details:    state,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del adjunto: %w", err)
	}
	return nil
}

// parseTime interpreta una marca de tiempo del servidor, en UTC.
func parseTime(value string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	return time.Time{}
}

// processImageIfNeeded detecta si el contenido es una imagen JPEG o PNG y,
// si supera la dimensión máxima permitida, la redimensiona con interpolación
// de alta calidad y la recomprime. Devuelve el contenido procesado y el
// mediaType actualizado (siempre image/jpeg para JPEG, image/png para PNG).
func processImageIfNeeded(content []byte, filename, mediaType string) ([]byte, string) {
	// Detectar por magic bytes (más fiable que mediaType o extensión).
	imgFormat := detectImageFormat(content)
	if imgFormat == "" {
		return content, mediaType // no es imagen conocida, no procesar
	}

	// Decodificar imagen.
	img, err := decodeImage(bytes.NewReader(content), imgFormat)
	if err != nil {
		// Si falla la decodificación, guardar original.
		return content, mediaType
	}

	// Verificar si necesita redimensionamiento.
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	maxDim := width
	if height > maxDim {
		maxDim = height
	}
	if maxDim <= maxImageDimension {
		return content, mediaType // ya está dentro del límite
	}

	// Calcular nuevas dimensiones manteniendo aspecto.
	var newWidth, newHeight int
	if width >= height {
		newWidth = maxImageDimension
		newHeight = (height * maxImageDimension) / width
	} else {
		newHeight = maxImageDimension
		newWidth = (width * maxImageDimension) / height
	}

	// Redimensionar con interpolación CatmullRom (alta calidad).
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)

	// Re-codificar con compresión.
	var buf bytes.Buffer
	switch imgFormat {
	case "jpeg":
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality})
		mediaType = "image/jpeg"
	case "png":
		// png.Encode usa compresión por defecto (BestCompression).
		encoder := png.Encoder{CompressionLevel: png.BestCompression}
		err = encoder.Encode(&buf, dst)
		mediaType = "image/png"
	}
	if err != nil {
		return content, mediaType // si falla, original
	}

	processed := buf.Bytes()
	// Si el procesado no ahorra espacio (raro), usar original.
	if len(processed) >= len(content) {
		return content, mediaType
	}
	return processed, mediaType
}

// detectImageFormat identifica el formato por magic bytes.
func detectImageFormat(content []byte) string {
	if len(content) < 8 {
		return ""
	}
	// JPEG: FF D8 FF
	if content[0] == 0xFF && content[1] == 0xD8 && content[2] == 0xFF {
		return "jpeg"
	}
	// PNG: 89 50 4E 47 0D 0A 1A 0A
	if len(content) >= 8 && content[0] == 0x89 && content[1] == 0x50 && content[2] == 0x4E && content[3] == 0x47 &&
		content[4] == 0x0D && content[5] == 0x0A && content[6] == 0x1A && content[7] == 0x0A {
		return "png"
	}
	// WebP: RIFF....WEBP
	if len(content) >= 12 && content[0] == 'R' && content[1] == 'I' && content[2] == 'F' && content[3] == 'F' &&
		content[8] == 'W' && content[9] == 'E' && content[10] == 'B' && content[11] == 'P' {
		return "webp"
	}
	return ""
}

// decodeImage decodifica una imagen según su formato.
func decodeImage(r io.Reader, format string) (image.Image, error) {
	switch format {
	case "jpeg":
		return jpeg.Decode(r)
	case "png":
		return png.Decode(r)
	case "webp":
		// WebP no está en stdlib; para v1 lo omitimos (se guardará tal cual).
		return nil, fmt.Errorf("webp no soportado en v1")
	default:
		return nil, fmt.Errorf("formato no soportado: %s", format)
	}
}
