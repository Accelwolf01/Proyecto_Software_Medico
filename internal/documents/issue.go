package documents

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores de la emisión de documentos.
var (
	// ErrDocumentTypeDisabled indica que el tipo existe pero no admite emisiones.
	ErrDocumentTypeDisabled = errors.New("el tipo de documento está desactivado")
	// ErrPatientNotFound indica que el paciente indicado no existe.
	ErrPatientNotFound = errors.New("el paciente no existe")
	// ErrPatientRequired indica que el tipo exige un paciente y no se indicó.
	ErrPatientRequired = errors.New("el tipo de documento exige un paciente")
	// ErrMissingValues indica marcadores de la plantilla sin valor al emitir.
	ErrMissingValues = errors.New("faltan valores para los marcadores de la plantilla")
	// ErrInvalidDocument indica datos inválidos de la emisión.
	ErrInvalidDocument = errors.New("datos del documento inválidos")
	// ErrDocumentNotFound indica que no existe un documento emitido con ese id.
	ErrDocumentNotFound = errors.New("el documento emitido no existe")
	// ErrRecordNotFound indica que no existe la atención a la que se quiere
	// adjuntar el documento.
	ErrRecordNotFound = errors.New("la atención no existe")
	// ErrDocumentFile indica que el PDF guardado no coincide con su huella o no
	// está disponible.
	ErrDocumentFile = errors.New("el archivo del documento no coincide con su huella")
)

const (
	// maxValueRunes limita cada valor de marcador.
	maxValueRunes = 4000
	// maxValueCount limita cuántos marcadores puede pedir una plantilla.
	maxValueCount = 50
	// maxIssuedBodyRunes limita el cuerpo ya resuelto.
	maxIssuedBodyRunes = 40000
)

// placeholderPattern reconoce los marcadores {{clave}} del cuerpo de la
// plantilla. La clave se escribe en minúsculas, con dígitos y guion bajo.
var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z][a-zA-Z0-9_]*)\s*\}\}`)

// builtinPlaceholders son los valores que el servidor resuelve sin preguntar.
// La interfaz muestra campos solo para las claves que no están en esta lista.
var builtinPlaceholders = map[string]bool{
	"paciente":           true,
	"paciente_documento": true,
	"fecha":              true,
	"numero":             true,
	"profesional":        true,
	"tipo":               true,
}

// Issued es un documento emitido: el artefacto congelado.
type Issued struct {
	ID                int64
	TypeCode          string
	TypeName          string
	PatientID         int64
	PatientName       string
	PatientDocument   string
	Sequence          int
	Number            string
	Title             string
	Body              string
	ContentHash       string
	TemplateVersionID int64
	TemplateVersion   int
	TemplateBodyHash  string
	PDFSHA256         string
	PDFSize           int64
	IssuedBy          int64
	IssuerName        string
	IssuedAt          time.Time
	// RecordID es la atención a la que quedó adjunto el PDF; cero cuando se
	// emitió sin atención.
	RecordID int64
}

// IssueInput reúne los datos para emitir un documento.
type IssueInput struct {
	TypeCode  string
	PatientID int64
	// RecordID, si es mayor que cero, adjunta el PDF a esa atención de la
	// historia clínica. La atención manda sobre el paciente: si se indican los
	// dos, deben coincidir.
	RecordID int64
	// Values resuelve los marcadores propios de la plantilla, por ejemplo
	// "medicamentos" o "indicaciones". Las claves del sistema no se aceptan.
	Values map[string]string
}

// RenderInput es lo que el renderizador necesita para armar el PDF. No consulta
// la base: recibe todo resuelto.
type RenderInput struct {
	Number          string
	TypeName        string
	Title           string
	Body            string
	PatientName     string
	PatientDocument string
	PatientMissing  bool
	Professional    string
	IssuedAt        time.Time
	TemplateVersion int
	ContentHash     string
}

// Renderer convierte un documento congelado en un PDF. Es un puerto: el dominio
// no depende de la biblioteca concreta (ADR 0027).
type Renderer interface {
	Render(RenderInput) ([]byte, error)
}

// RecordAttacher adjunta un documento emitido a una atención dentro de la
// transacción del emisor. Lo implementa la historia clínica; el dominio de
// documentos no conoce su almacenamiento.
type RecordAttacher interface {
	AttachDocumentTx(ctx context.Context, tx *sql.Tx, actorID, recordID, documentID int64, filename string, content []byte) error
}

// IssuingService emite documentos, numera, congela el contenido y guarda el PDF.
// Es un servicio aparte del catálogo para que una emisión no cargue con la
// administración de plantillas.
type IssuingService struct {
	db       *sql.DB
	dir      string
	renderer Renderer
	auditor  permissions.Auditor
	records  RecordAttacher
	now      func() time.Time
}

// NewIssuingService construye el servicio de emisión. Los PDF se guardan bajo
// dir/documents. El renderizador no puede ser nil; el auditor y el adjuntador
// de la historia pueden ser nil (pruebas de esquema y emisiones sin atención).
func NewIssuingService(db *sql.DB, dir string, renderer Renderer, auditor permissions.Auditor, records RecordAttacher) *IssuingService {
	return &IssuingService{
		db:       db,
		dir:      dir,
		renderer: renderer,
		auditor:  auditor,
		records:  records,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

const issuedColumns = `d.id, d.type_code, COALESCE(t.name, ''), COALESCE(d.patient_id, 0),
	d.patient_name, d.patient_document, d.sequence, d.number, d.title, d.body,
	d.content_hash, d.template_version_id, d.template_version, d.template_body_hash,
	d.pdf_sha256, d.pdf_size, d.issued_by, COALESCE(u.full_name, ''), d.issued_at,
	COALESCE(a.record_id, 0)`

// Issue emite un documento: resuelve los marcadores contra la versión vigente,
// calcula el número correlativo, congela el contenido, genera el PDF y registra
// todo en una transacción. El PDF se escribe antes de confirmar; si la escritura
// falla no queda fila.
func (s *IssuingService) Issue(ctx context.Context, actorID int64, in IssueInput) (Issued, error) {
	typeCode := strings.TrimSpace(in.TypeCode)
	if typeCode == "" {
		return Issued{}, fmt.Errorf("%w: falta el tipo de documento", ErrInvalidDocument)
	}
	if in.PatientID < 0 {
		return Issued{}, fmt.Errorf("%w: paciente inválido", ErrInvalidDocument)
	}
	if in.RecordID < 0 {
		return Issued{}, fmt.Errorf("%w: atención inválida", ErrInvalidDocument)
	}
	values, err := cleanValues(in.Values)
	if err != nil {
		return Issued{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Issued{}, fmt.Errorf("iniciar la transacción del documento: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		typeName        string
		prefix          string
		requiresPatient int
		enabled         int
		versionID       int64
		versionNumber   int
		title           string
		templateBody    string
		templateHash    string
	)
	err = tx.QueryRowContext(ctx,
		`SELECT t.name, t.number_prefix, t.requires_patient, t.enabled,
		        v.id, v.version, v.title, v.body, v.body_hash
		   FROM document_types t
		   JOIN document_templates dt ON dt.type_code = t.code
		   JOIN document_template_versions v ON v.template_id = dt.id
		  WHERE t.code = ?
		  ORDER BY v.version DESC
		  LIMIT 1`, typeCode).
		Scan(&typeName, &prefix, &requiresPatient, &enabled,
			&versionID, &versionNumber, &title, &templateBody, &templateHash)
	if errors.Is(err, sql.ErrNoRows) {
		// Puede faltar el tipo o la plantilla publicada.
		var exists int
		checkErr := tx.QueryRowContext(ctx,
			"SELECT 1 FROM document_types WHERE code = ?", typeCode).Scan(&exists)
		switch {
		case checkErr == nil:
			return Issued{}, fmt.Errorf("%w: %q", ErrTemplateNotFound, typeCode)
		case errors.Is(checkErr, sql.ErrNoRows):
			return Issued{}, fmt.Errorf("%w: %q", ErrTypeNotFound, typeCode)
		default:
			return Issued{}, fmt.Errorf("comprobar el tipo de documento: %w", checkErr)
		}
	}
	if err != nil {
		return Issued{}, fmt.Errorf("consultar el tipo y la plantilla del documento: %w", err)
	}
	if enabled != 1 {
		return Issued{}, fmt.Errorf("%w: %q", ErrDocumentTypeDisabled, typeCode)
	}

	// La atención manda sobre el paciente: si se indica, se hereda su paciente y
	// se rechaza cualquier discordancia.
	if in.RecordID > 0 {
		if s.records == nil {
			return Issued{}, errors.New("la historia clínica no está disponible para adjuntar el documento")
		}
		var recordPatient int64
		err := tx.QueryRowContext(ctx,
			"SELECT patient_id FROM clinical_records WHERE id = ?", in.RecordID).Scan(&recordPatient)
		if errors.Is(err, sql.ErrNoRows) {
			return Issued{}, ErrRecordNotFound
		}
		if err != nil {
			return Issued{}, fmt.Errorf("consultar la atención del documento: %w", err)
		}
		if in.PatientID > 0 && in.PatientID != recordPatient {
			return Issued{}, fmt.Errorf("%w: la atención pertenece a otro paciente", ErrInvalidDocument)
		}
		in.PatientID = recordPatient
	}

	var (
		patientName     string
		patientDocument string
	)
	if requiresPatient == 1 && in.PatientID <= 0 {
		return Issued{}, ErrPatientRequired
	}
	if in.PatientID > 0 {
		var documentType, documentNumber string
		err := tx.QueryRowContext(ctx,
			"SELECT full_name, document_type, document_number FROM patients WHERE id = ?", in.PatientID).
			Scan(&patientName, &documentType, &documentNumber)
		if errors.Is(err, sql.ErrNoRows) {
			return Issued{}, ErrPatientNotFound
		}
		if err != nil {
			return Issued{}, fmt.Errorf("consultar el paciente del documento: %w", err)
		}
		// El número puede venir ya con el prefijo del tipo (los datos de
		// demostración lo traen así); no se repite.
		patientDocument = strings.TrimSpace(documentNumber)
		if documentType != "" && !strings.HasPrefix(strings.ToUpper(patientDocument), strings.ToUpper(documentType)) {
			patientDocument = strings.TrimSpace(documentType) + " " + patientDocument
		}
	}

	var sequence int
	if err := tx.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(sequence), 0) + 1 FROM issued_documents WHERE type_code = ?", typeCode).
		Scan(&sequence); err != nil {
		return Issued{}, fmt.Errorf("calcular la secuencia del documento: %w", err)
	}
	number := fmt.Sprintf("%s-%06d", prefix, sequence)

	var issuerName string
	if err := tx.QueryRowContext(ctx, "SELECT full_name FROM users WHERE id = ?", actorID).Scan(&issuerName); err != nil {
		return Issued{}, fmt.Errorf("consultar el emisor del documento: %w", err)
	}

	body, err := resolveBody(templateBody, values, map[string]string{
		"paciente":           patientName,
		"paciente_documento": patientDocument,
		"fecha":              now.Local().Format("02/01/2006"),
		"numero":             number,
		"profesional":        issuerName,
		"tipo":               typeName,
	})
	if err != nil {
		return Issued{}, err
	}

	issued := Issued{
		TypeCode: typeCode, TypeName: typeName, PatientID: in.PatientID,
		PatientName: patientName, PatientDocument: patientDocument,
		Sequence: sequence, Number: number, Title: title, Body: body,
		TemplateVersionID: versionID, TemplateVersion: versionNumber,
		TemplateBodyHash: templateHash,
		IssuedBy:         actorID, IssuerName: issuerName, IssuedAt: now,
	}
	issued.ContentHash = contentHash(issued)

	pdf, err := s.renderer.Render(RenderInput{
		Number:          issued.Number,
		TypeName:        issued.TypeName,
		Title:           issued.Title,
		Body:            issued.Body,
		PatientName:     issued.PatientName,
		PatientDocument: issued.PatientDocument,
		PatientMissing:  issued.PatientID == 0,
		Professional:    issued.IssuerName,
		IssuedAt:        issued.IssuedAt,
		TemplateVersion: issued.TemplateVersion,
		ContentHash:     issued.ContentHash,
	})
	if err != nil {
		return Issued{}, fmt.Errorf("generar el PDF del documento: %w", err)
	}
	if len(pdf) == 0 {
		return Issued{}, errors.New("el renderizador devolvió un PDF vacío")
	}
	sum := sha256.Sum256(pdf)
	issued.PDFSHA256 = hex.EncodeToString(sum[:])
	issued.PDFSize = int64(len(pdf))
	if err := s.writePDF(issued.PDFSHA256, pdf); err != nil {
		return Issued{}, err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO issued_documents
		     (type_code, patient_id, sequence, number, title, body, patient_name,
		      patient_document, content_hash, template_version_id, template_version,
		      template_body_hash, pdf_sha256, pdf_size, issued_by, issued_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		issued.TypeCode, nullableID(issued.PatientID), issued.Sequence, issued.Number,
		issued.Title, issued.Body, issued.PatientName, issued.PatientDocument,
		issued.ContentHash, issued.TemplateVersionID, issued.TemplateVersion,
		issued.TemplateBodyHash, issued.PDFSHA256, issued.PDFSize,
		issued.IssuedBy, stamp(issued.IssuedAt))
	if err != nil {
		return Issued{}, fmt.Errorf("guardar el documento emitido: %w", err)
	}
	issued.ID, err = res.LastInsertId()
	if err != nil {
		return Issued{}, fmt.Errorf("obtener el id del documento emitido: %w", err)
	}
	issued.RecordID = in.RecordID

	if err := s.auditIssue(ctx, tx, issued); err != nil {
		return Issued{}, err
	}
	if issued.RecordID > 0 {
		// El adjunto entra en la misma transacción: si falla, no queda documento
		// emitido sin su copia en la historia.
		if err := s.records.AttachDocumentTx(ctx, tx, actorID, issued.RecordID, issued.ID,
			issued.Number+".pdf", pdf); err != nil {
			return Issued{}, fmt.Errorf("adjuntar el documento a la atención: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Issued{}, fmt.Errorf("confirmar el documento emitido: %w", err)
	}
	return issued, nil
}

// Get devuelve un documento emitido por su identificador.
func (s *IssuingService) Get(ctx context.Context, id int64) (Issued, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+issuedColumns+`
		   FROM issued_documents d
		   LEFT JOIN document_types t ON t.code = d.type_code
		   LEFT JOIN users u ON u.id = d.issued_by
		   LEFT JOIN record_attachments a ON a.issued_document_id = d.id
		  WHERE d.id = ?`, id)
	issued, err := scanIssued(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Issued{}, ErrDocumentNotFound
	}
	if err != nil {
		return Issued{}, fmt.Errorf("leer el documento emitido: %w", err)
	}
	return issued, nil
}

// List devuelve los documentos emitidos, del más nuevo al más viejo. Con
// patientID mayor que cero filtra por paciente; con cero, devuelve los últimos
// doscientos.
func (s *IssuingService) List(ctx context.Context, patientID int64) ([]Issued, error) {
	query := `SELECT ` + issuedColumns + `
		   FROM issued_documents d
		   LEFT JOIN document_types t ON t.code = d.type_code
		   LEFT JOIN users u ON u.id = d.issued_by
		   LEFT JOIN record_attachments a ON a.issued_document_id = d.id`
	args := []any{}
	if patientID > 0 {
		query += " WHERE d.patient_id = ?"
		args = append(args, patientID)
	}
	query += " ORDER BY d.issued_at DESC, d.id DESC LIMIT 200"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar los documentos emitidos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Issued
	for rows.Next() {
		issued, err := scanIssued(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, issued)
	}
	return out, rows.Err()
}

// ForRecords devuelve, por atención, los documentos emitidos que tiene
// adjuntos. Es la consulta que alimenta el aviso de una aclaración: los
// documentos se congelaron antes y no cambian con la corrección.
func (s *IssuingService) ForRecords(ctx context.Context, recordIDs []int64) (map[int64][]Issued, error) {
	out := make(map[int64][]Issued)
	seen := make(map[int64]bool, len(recordIDs))
	ids := make([]int64, 0, len(recordIDs))
	for _, id := range recordIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}

	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	query := `SELECT ` + issuedColumns + `
		   FROM issued_documents d
		   LEFT JOIN document_types t ON t.code = d.type_code
		   LEFT JOIN users u ON u.id = d.issued_by
		   JOIN record_attachments a ON a.issued_document_id = d.id
		  WHERE a.record_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)
		  ORDER BY a.record_id, d.issued_at, d.id`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar los documentos de las atenciones: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		issued, err := scanIssued(rows)
		if err != nil {
			return nil, err
		}
		out[issued.RecordID] = append(out[issued.RecordID], issued)
	}
	return out, rows.Err()
}

// PDF devuelve el documento y el contenido del PDF, después de comprobar que el
// archivo coincide con la huella guardada. Una edición por fuera de la
// aplicación se detecta aquí.
func (s *IssuingService) PDF(ctx context.Context, id int64) (Issued, []byte, error) {
	issued, err := s.Get(ctx, id)
	if err != nil {
		return Issued{}, nil, err
	}
	content, err := os.ReadFile(s.pdfPath(issued.PDFSHA256))
	if err != nil {
		return Issued{}, nil, fmt.Errorf("%w: %v", ErrDocumentFile, err)
	}
	sum := sha256.Sum256(content)
	if hex.EncodeToString(sum[:]) != issued.PDFSHA256 {
		return Issued{}, nil, ErrDocumentFile
	}
	return issued, content, nil
}

// --- auxiliares ---

// resolveBody reemplaza los marcadores del cuerpo. Si falta un valor, devuelve
// ErrMissingValues con las claves que faltan: un documento legal no sale con
// marcas visibles.
func resolveBody(body string, values, builtins map[string]string) (string, error) {
	var missing []string
	seen := map[string]bool{}
	resolved := placeholderPattern.ReplaceAllStringFunc(body, func(match string) string {
		key := strings.ToLower(placeholderPattern.FindStringSubmatch(match)[1])
		if value, ok := builtins[key]; ok {
			return value
		}
		if value, ok := values[key]; ok {
			return value
		}
		if !seen[key] {
			seen[key] = true
			missing = append(missing, key)
		}
		return match
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%w: %s", ErrMissingValues, strings.Join(missing, ", "))
	}
	if strings.Contains(resolved, "{{") {
		return "", fmt.Errorf("%w: la plantilla usa un marcador con formato inválido (se espera {{clave}})", ErrInvalidDocument)
	}
	if utf8.RuneCountInString(resolved) > maxIssuedBodyRunes {
		return "", fmt.Errorf("%w: el cuerpo resuelto supera %d caracteres", ErrInvalidDocument, maxIssuedBodyRunes)
	}
	if strings.TrimSpace(resolved) == "" {
		return "", fmt.Errorf("%w: el cuerpo resuelto está vacío", ErrInvalidDocument)
	}
	return resolved, nil
}

// cleanValues normaliza y valida los valores propios de la plantilla.
func cleanValues(values map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(values))
	for rawKey, rawValue := range values {
		key := strings.ToLower(strings.TrimSpace(rawKey))
		if !typeCodePattern.MatchString(key) {
			return nil, fmt.Errorf("%w: clave de marcador inválida %q", ErrInvalidDocument, rawKey)
		}
		if builtinPlaceholders[key] {
			return nil, fmt.Errorf("%w: el marcador %q lo resuelve el sistema", ErrInvalidDocument, key)
		}
		value := strings.TrimSpace(rawValue)
		if utf8.RuneCountInString(value) > maxValueRunes {
			return nil, fmt.Errorf("%w: el valor de %q supera %d caracteres", ErrInvalidDocument, key, maxValueRunes)
		}
		out[key] = value
	}
	if len(out) > maxValueCount {
		return nil, fmt.Errorf("%w: la plantilla pide demasiados valores", ErrInvalidDocument)
	}
	return out, nil
}

// contentHash sella el contenido congelado. El orden es fijo y no depende de
// mapas: la misma emisión produce el mismo hash.
func contentHash(d Issued) string {
	canonical := strings.Join([]string{
		"type=" + d.TypeCode,
		"number=" + d.Number,
		"title=" + d.Title,
		"body=" + d.Body,
		"patient_name=" + d.PatientName,
		"patient_document=" + d.PatientDocument,
		"template_version_id=" + fmt.Sprintf("%d", d.TemplateVersionID),
		"template_body_hash=" + d.TemplateBodyHash,
		"issued_at=" + stamp(d.IssuedAt),
	}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func (s *IssuingService) pdfPath(sha string) string {
	prefix := sha
	if len(prefix) > 2 {
		prefix = prefix[:2]
	}
	return filepath.Join(s.dir, "documents", prefix, sha+".pdf")
}

// writePDF guarda el PDF de forma atómica y deduplicado por contenido.
func (s *IssuingService) writePDF(sha string, content []byte) error {
	path := s.pdfPath(sha)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("comprobar el archivo del documento: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("crear el directorio del documento: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "*.tmp")
	if err != nil {
		return fmt.Errorf("crear el archivo temporal del documento: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("escribir el archivo temporal del documento: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sincronizar el archivo temporal del documento: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cerrar el archivo temporal del documento: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if _, statErr := os.Stat(path); statErr == nil {
			return nil
		}
		return fmt.Errorf("guardar el archivo del documento: %w", err)
	}
	committed = true
	return nil
}

func (s *IssuingService) auditIssue(ctx context.Context, tx *sql.Tx, d Issued) error {
	if s.auditor == nil {
		return nil
	}
	details := map[string]any{
		"type_code":          d.TypeCode,
		"number":             d.Number,
		"sequence":           d.Sequence,
		"patient_id":         d.PatientID,
		"template_version":   d.TemplateVersion,
		"template_body_hash": d.TemplateBodyHash,
		"content_hash":       d.ContentHash,
		"pdf_sha256":         d.PDFSHA256,
		"record_id":          d.RecordID,
	}
	entry := audit.Entry{
		ActorID:    d.IssuedBy,
		Action:     "document.issue",
		EntityType: "issued_document",
		EntityID:   fmt.Sprintf("%d", d.ID),
		AfterHash:  audit.HashState(details),
		Details:    mustJSON(details),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del documento emitido: %w", err)
	}
	return nil
}

func scanIssued(row interface{ Scan(dest ...any) error }) (Issued, error) {
	var (
		d        Issued
		patient  sql.NullInt64
		issuedAt string
	)
	if err := row.Scan(&d.ID, &d.TypeCode, &d.TypeName, &patient, &d.PatientName,
		&d.PatientDocument, &d.Sequence, &d.Number, &d.Title, &d.Body,
		&d.ContentHash, &d.TemplateVersionID, &d.TemplateVersion, &d.TemplateBodyHash,
		&d.PDFSHA256, &d.PDFSize, &d.IssuedBy, &d.IssuerName, &issuedAt, &d.RecordID); err != nil {
		return Issued{}, err
	}
	if patient.Valid {
		d.PatientID = patient.Int64
	}
	d.IssuedAt = parseTime(issuedAt)
	return d, nil
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}
