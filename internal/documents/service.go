// Package documents administra el catálogo de tipos de documento y las
// plantillas versionadas que el consultorio usa para emitirlos.
//
// El tipo de documento es un dato: agregar "certificado médico" o "remisión" es
// una fila más, con su prefijo de numeración. La plantilla pertenece al tipo y
// se publica por versiones: editar crea la siguiente y deja la anterior intacta,
// porque un documento emitido queda atado a la versión con la que se emitió.
package documents

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores del catálogo de documentos.
var (
	// ErrTypeNotFound indica que no existe un tipo de documento con ese código.
	ErrTypeNotFound = errors.New("el tipo de documento no existe")
	// ErrTypeCodeTaken indica que ya hay un tipo con ese código.
	ErrTypeCodeTaken = errors.New("ya existe un tipo de documento con ese código")
	// ErrInvalidType indica datos inválidos de un tipo de documento.
	ErrInvalidType = errors.New("datos del tipo de documento inválidos")
	// ErrTemplateNotFound indica que el tipo todavía no tiene una plantilla
	// publicada.
	ErrTemplateNotFound = errors.New("la plantilla del documento no existe")
	// ErrInvalidTemplate indica datos inválidos de una versión de plantilla.
	ErrInvalidTemplate = errors.New("datos de la plantilla inválidos")
)

// typeCodePattern exige una clave estable en minúsculas, con dígitos y guion
// bajo. Es la misma forma que usan los códigos del resto del sistema.
var typeCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// prefixPattern exige un prefijo corto de numeración, en mayúsculas.
var prefixPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)

const (
	// maxTitleRunes limita el título de una versión.
	maxTitleRunes = 200
	// maxBodyRunes limita el cuerpo de una plantilla. Un documento clínico es
	// texto, no un archivo: el adjunto tiene su propio camino.
	maxBodyRunes = 20000
	// maxChangeNoteRunes limita la nota de cambio.
	maxChangeNoteRunes = 500
)

// Type es un tipo de documento del consultorio.
type Type struct {
	ID              int64
	Code            string
	Name            string
	NumberPrefix    string
	RequiresPatient bool
	Position        int
	Enabled         bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// TypeInput reúne los datos para dar de alta un tipo.
type TypeInput struct {
	Code            string
	Name            string
	NumberPrefix    string
	RequiresPatient bool
}

// Template es la plantilla de un tipo. No tiene cuerpo: el cuerpo está en sus
// versiones.
type Template struct {
	ID        int64
	TypeCode  string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Version es una versión publicada del cuerpo de una plantilla.
type Version struct {
	ID            int64
	TemplateID    int64
	Version       int
	Title         string
	Body          string
	BodyHash      string
	ChangeNote    string
	PublishedBy   int64
	PublisherName string
	PublishedAt   time.Time
}

// VersionInput reúne los datos de una versión nueva.
type VersionInput struct {
	Title      string
	Body       string
	ChangeNote string
}

// Service administra tipos y plantillas de documentos.
type Service struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewService construye el servicio sobre la base dada. El auditor puede ser nil
// en pruebas de esquema, en cuyo caso no se registran eventos.
func NewService(db *sql.DB, auditor permissions.Auditor) *Service {
	return &Service{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const typeColumns = `id, code, name, number_prefix, requires_patient, position, enabled, created_at, updated_at`

// ListTypes devuelve todos los tipos, activos y desactivados, en el orden en que
// el consultorio los presenta.
func (s *Service) ListTypes(ctx context.Context) ([]Type, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+typeColumns+" FROM document_types ORDER BY position, id")
	if err != nil {
		return nil, fmt.Errorf("consultar los tipos de documento: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Type
	for rows.Next() {
		t, err := scanType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// EnabledTypes devuelve solo los tipos activos.
func (s *Service) EnabledTypes(ctx context.Context) ([]Type, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+typeColumns+" FROM document_types WHERE enabled = 1 ORDER BY position, id")
	if err != nil {
		return nil, fmt.Errorf("consultar los tipos de documento activos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Type
	for rows.Next() {
		t, err := scanType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CreateType agrega un tipo de documento. El código se normaliza a minúsculas y
// no se puede repetir; el prefijo se guarda en mayúsculas.
func (s *Service) CreateType(ctx context.Context, actorID int64, in TypeInput) (Type, error) {
	code := strings.ToLower(strings.TrimSpace(in.Code))
	name := strings.TrimSpace(in.Name)
	prefix := strings.ToUpper(strings.TrimSpace(in.NumberPrefix))
	if !typeCodePattern.MatchString(code) {
		return Type{}, fmt.Errorf("%w: el código debe empezar con letra y usar minúsculas, dígitos o guion bajo", ErrInvalidType)
	}
	if name == "" {
		return Type{}, fmt.Errorf("%w: el nombre es obligatorio", ErrInvalidType)
	}
	if !prefixPattern.MatchString(prefix) {
		return Type{}, fmt.Errorf("%w: el prefijo debe tener entre 1 y 8 letras o dígitos", ErrInvalidType)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Type{}, fmt.Errorf("iniciar la transacción del tipo de documento: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, "SELECT 1 FROM document_types WHERE code = ?", code).Scan(&exists)
	switch {
	case err == nil:
		return Type{}, fmt.Errorf("%w: %q", ErrTypeCodeTaken, code)
	case !errors.Is(err, sql.ErrNoRows):
		return Type{}, fmt.Errorf("comprobar el código del tipo de documento: %w", err)
	}

	var position int
	if err := tx.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(position), -1) + 1 FROM document_types").Scan(&position); err != nil {
		return Type{}, fmt.Errorf("calcular la posición del tipo de documento: %w", err)
	}

	created := Type{
		Code:            code,
		Name:            name,
		NumberPrefix:    prefix,
		RequiresPatient: in.RequiresPatient,
		Position:        position,
		Enabled:         true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO document_types (code, name, number_prefix, requires_patient, position, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		code, name, prefix, boolToInt(in.RequiresPatient), position, stamp(now), stamp(now))
	if err != nil {
		return Type{}, fmt.Errorf("guardar el tipo de documento: %w", err)
	}
	created.ID, err = res.LastInsertId()
	if err != nil {
		return Type{}, fmt.Errorf("obtener el id del tipo de documento: %w", err)
	}

	if err := s.auditType(ctx, tx, actorID, "document.type.create", created); err != nil {
		return Type{}, err
	}
	if err := tx.Commit(); err != nil {
		return Type{}, fmt.Errorf("confirmar el tipo de documento: %w", err)
	}
	return created, nil
}

// SetTypeEnabled activa o desactiva un tipo. Desactivar no borra: las plantillas
// y los documentos ya emitidos siguen existiendo.
func (s *Service) SetTypeEnabled(ctx context.Context, actorID int64, code string, enabled bool) (Type, error) {
	code = strings.TrimSpace(code)
	before, err := s.typeByCode(ctx, code)
	if err != nil {
		return Type{}, err
	}
	if before.Enabled == enabled {
		return before, nil
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Type{}, fmt.Errorf("iniciar la transacción del tipo de documento: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE document_types SET enabled = ?, updated_at = ? WHERE code = ?",
		boolToInt(enabled), stamp(now), code); err != nil {
		return Type{}, fmt.Errorf("cambiar el estado del tipo de documento: %w", err)
	}

	after := before
	after.Enabled = enabled
	after.UpdatedAt = now

	action := "document.type.enable"
	if !enabled {
		action = "document.type.disable"
	}
	if err := s.auditType(ctx, tx, actorID, action, after); err != nil {
		return Type{}, err
	}
	if err := tx.Commit(); err != nil {
		return Type{}, fmt.Errorf("confirmar el estado del tipo de documento: %w", err)
	}
	return after, nil
}

// TemplateHistory devuelve la plantilla del tipo y todas sus versiones, de la
// más nueva a la más vieja. Un tipo sin plantilla es válido: devuelve una
// plantilla vacía y ninguna versión. Un tipo inexistente devuelve
// ErrTypeNotFound.
func (s *Service) TemplateHistory(ctx context.Context, typeCode string) (Template, []Version, error) {
	typeCode = strings.TrimSpace(typeCode)
	if _, err := s.typeByCode(ctx, typeCode); err != nil {
		return Template{}, nil, err
	}

	var (
		tmpl      Template
		createdAt string
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT id, type_code, name, created_at, updated_at FROM document_templates WHERE type_code = ?", typeCode).
		Scan(&tmpl.ID, &tmpl.TypeCode, &tmpl.Name, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{TypeCode: typeCode}, nil, nil
	}
	if err != nil {
		return Template{}, nil, fmt.Errorf("consultar la plantilla del documento: %w", err)
	}
	tmpl.CreatedAt = parseTime(createdAt)
	tmpl.UpdatedAt = parseTime(updatedAt)

	versions, err := s.versions(ctx, tmpl.ID)
	if err != nil {
		return Template{}, nil, err
	}
	return tmpl, versions, nil
}

// CurrentVersion devuelve la plantilla del tipo y su última versión publicada.
// Si no hay ninguna, devuelve ErrTemplateNotFound.
func (s *Service) CurrentVersion(ctx context.Context, typeCode string) (Template, Version, error) {
	tmpl, versions, err := s.TemplateHistory(ctx, typeCode)
	if err != nil {
		return Template{}, Version{}, err
	}
	if len(versions) == 0 {
		return Template{}, Version{}, fmt.Errorf("%w: %q", ErrTemplateNotFound, typeCode)
	}
	return tmpl, versions[0], nil
}

// PublishVersion agrega una versión nueva a la plantilla del tipo. Crea la
// plantilla si es la primera. No edita ninguna versión anterior: el número
// siguiente se calcula dentro de la misma transacción y la tabla es append-only.
// El cambio y su rastro de auditoría se confirman juntos.
func (s *Service) PublishVersion(ctx context.Context, actorID int64, typeCode string, in VersionInput) (Version, error) {
	typeCode = strings.TrimSpace(typeCode)
	title := strings.TrimSpace(in.Title)
	body := normalizeBody(in.Body)
	changeNote := strings.TrimSpace(in.ChangeNote)

	if title == "" {
		return Version{}, fmt.Errorf("%w: el título es obligatorio", ErrInvalidTemplate)
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return Version{}, fmt.Errorf("%w: el título supera %d caracteres", ErrInvalidTemplate, maxTitleRunes)
	}
	if body == "" {
		return Version{}, fmt.Errorf("%w: el cuerpo es obligatorio", ErrInvalidTemplate)
	}
	if utf8.RuneCountInString(body) > maxBodyRunes {
		return Version{}, fmt.Errorf("%w: el cuerpo supera %d caracteres", ErrInvalidTemplate, maxBodyRunes)
	}
	if utf8.RuneCountInString(changeNote) > maxChangeNoteRunes {
		return Version{}, fmt.Errorf("%w: la nota de cambio supera %d caracteres", ErrInvalidTemplate, maxChangeNoteRunes)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Version{}, fmt.Errorf("iniciar la transacción de la plantilla: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var typeName string
	err = tx.QueryRowContext(ctx, "SELECT name FROM document_types WHERE code = ?", typeCode).Scan(&typeName)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, fmt.Errorf("%w: %q", ErrTypeNotFound, typeCode)
	}
	if err != nil {
		return Version{}, fmt.Errorf("consultar el tipo de documento: %w", err)
	}

	var templateID int64
	err = tx.QueryRowContext(ctx,
		"SELECT id FROM document_templates WHERE type_code = ?", typeCode).Scan(&templateID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, insertErr := tx.ExecContext(ctx,
			`INSERT INTO document_templates (type_code, name, created_at, updated_at)
			 VALUES (?, ?, ?, ?)`,
			typeCode, typeName, stamp(now), stamp(now))
		if insertErr != nil {
			return Version{}, fmt.Errorf("crear la plantilla del documento: %w", insertErr)
		}
		templateID, err = res.LastInsertId()
		if err != nil {
			return Version{}, fmt.Errorf("obtener el id de la plantilla: %w", err)
		}
	case err != nil:
		return Version{}, fmt.Errorf("consultar la plantilla del documento: %w", err)
	default:
		if _, err := tx.ExecContext(ctx,
			"UPDATE document_templates SET updated_at = ? WHERE id = ?", stamp(now), templateID); err != nil {
			return Version{}, fmt.Errorf("marcar la plantilla como actualizada: %w", err)
		}
	}

	var version int
	if err := tx.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(version), 0) + 1 FROM document_template_versions WHERE template_id = ?",
		templateID).Scan(&version); err != nil {
		return Version{}, fmt.Errorf("calcular la versión siguiente: %w", err)
	}

	bodyHash := hashText(body)
	res, err := tx.ExecContext(ctx,
		`INSERT INTO document_template_versions
		     (template_id, version, title, body, body_hash, change_note, published_by, published_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		templateID, version, title, body, bodyHash, changeNote, actorID, stamp(now))
	if err != nil {
		return Version{}, fmt.Errorf("guardar la versión de la plantilla: %w", err)
	}
	versionID, err := res.LastInsertId()
	if err != nil {
		return Version{}, fmt.Errorf("obtener el id de la versión: %w", err)
	}

	var publisherName string
	if err := tx.QueryRowContext(ctx,
		"SELECT full_name FROM users WHERE id = ?", actorID).Scan(&publisherName); err != nil {
		return Version{}, fmt.Errorf("consultar el autor de la versión: %w", err)
	}

	published := Version{
		ID: versionID, TemplateID: templateID, Version: version,
		Title: title, Body: body, BodyHash: bodyHash, ChangeNote: changeNote,
		PublishedBy: actorID, PublisherName: publisherName, PublishedAt: now,
	}
	if err := s.auditVersion(ctx, tx, actorID, typeCode, published); err != nil {
		return Version{}, err
	}
	if err := tx.Commit(); err != nil {
		return Version{}, fmt.Errorf("confirmar la versión de la plantilla: %w", err)
	}
	return published, nil
}

// --- auxiliares ---

func (s *Service) typeByCode(ctx context.Context, code string) (Type, error) {
	if code == "" {
		return Type{}, fmt.Errorf("%w: falta el código", ErrTypeNotFound)
	}
	var (
		t         Type
		published int
		enabled   int
		createdAt string
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT "+typeColumns+" FROM document_types WHERE code = ?", code).
		Scan(&t.ID, &t.Code, &t.Name, &t.NumberPrefix, &published, &t.Position, &enabled, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Type{}, fmt.Errorf("%w: %q", ErrTypeNotFound, code)
	}
	if err != nil {
		return Type{}, fmt.Errorf("leer el tipo de documento: %w", err)
	}
	t.RequiresPatient = published == 1
	t.Enabled = enabled == 1
	t.CreatedAt = parseTime(createdAt)
	t.UpdatedAt = parseTime(updatedAt)
	return t, nil
}

func (s *Service) versions(ctx context.Context, templateID int64) ([]Version, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT v.id, v.template_id, v.version, v.title, v.body, v.body_hash, v.change_note,
		        v.published_by, COALESCE(u.full_name, ''), v.published_at
		   FROM document_template_versions v
		   LEFT JOIN users u ON u.id = v.published_by
		  WHERE v.template_id = ?
		  ORDER BY v.version DESC`, templateID)
	if err != nil {
		return nil, fmt.Errorf("consultar las versiones de la plantilla: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Version
	for rows.Next() {
		var (
			v         Version
			published string
		)
		if err := rows.Scan(&v.ID, &v.TemplateID, &v.Version, &v.Title, &v.Body, &v.BodyHash,
			&v.ChangeNote, &v.PublishedBy, &v.PublisherName, &published); err != nil {
			return nil, fmt.Errorf("leer una versión de la plantilla: %w", err)
		}
		v.PublishedAt = parseTime(published)
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanType(row interface{ Scan(dest ...any) error }) (Type, error) {
	var (
		t         Type
		requires  int
		enabled   int
		createdAt string
		updatedAt string
	)
	if err := row.Scan(&t.ID, &t.Code, &t.Name, &t.NumberPrefix, &requires, &t.Position, &enabled, &createdAt, &updatedAt); err != nil {
		return Type{}, fmt.Errorf("leer un tipo de documento: %w", err)
	}
	t.RequiresPatient = requires == 1
	t.Enabled = enabled == 1
	t.CreatedAt = parseTime(createdAt)
	t.UpdatedAt = parseTime(updatedAt)
	return t, nil
}

func (s *Service) auditType(ctx context.Context, tx *sql.Tx, actorID int64, action string, t Type) error {
	if s.auditor == nil {
		return nil
	}
	state := typeState(t)
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "document_type",
		EntityID:   t.Code,
		AfterHash:  audit.HashState(state),
		Details:    mustJSON(state),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del tipo de documento: %w", err)
	}
	return nil
}

func (s *Service) auditVersion(ctx context.Context, tx *sql.Tx, actorID int64, typeCode string, v Version) error {
	if s.auditor == nil {
		return nil
	}
	details := map[string]any{
		"type_code":   typeCode,
		"template_id": v.TemplateID,
		"version":     v.Version,
		"title":       v.Title,
		"body_hash":   v.BodyHash,
		"change_note": v.ChangeNote,
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     "document.template.publish",
		EntityType: "document_template",
		EntityID:   fmt.Sprintf("%d", v.TemplateID),
		AfterHash:  audit.HashState(details),
		Details:    mustJSON(details),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la plantilla: %w", err)
	}
	return nil
}

func typeState(t Type) map[string]any {
	return map[string]any{
		"code":             t.Code,
		"name":             t.Name,
		"number_prefix":    t.NumberPrefix,
		"requires_patient": t.RequiresPatient,
		"position":         t.Position,
		"enabled":          t.Enabled,
	}
}

// normalizeBody unifica los saltos de línea y quita el espacio sobrante del
// final. El texto se guarda tal como se escribió, salvo esa normalización, para
// que el hash no dependa del sistema desde donde se publicó.
func normalizeBody(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return strings.TrimRight(body, " \t\n")
}

// hashText devuelve el SHA-256 del texto, en hexadecimal.
func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func mustJSON(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func parseTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func stamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
