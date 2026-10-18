// Package clinical administra la historia clínica: las atenciones y sus
// correcciones.
//
// La historia es aditiva e inmutable. Un registro nace en borrador y se puede
// editar mientras lo esté; al firmarlo se sella quién y cuándo, y queda cerrado
// de por vida. Corregir no es editar: es agregar una nota aclaratoria que
// referencia al registro original por su id, de modo que el original y la
// aclaración convivan y ambos queden probados.
//
// Las marcas de tiempo las sella el servidor, en UTC: nunca se acepta una fecha
// provista por el cliente. El rechazo de escrituras sobre un registro firmado no
// depende de esta capa, sino de la propia base (ver la migración 0009), para que
// ninguna vía —ni siquiera una consulta suelta— pueda alterar lo ya firmado.
package clinical

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores del dominio clínico.
var (
	// ErrRecordNotFound indica que no existe un registro con ese identificador.
	ErrRecordNotFound = errors.New("el registro clínico no existe")
	// ErrInvalidRecord indica datos clínicos inválidos.
	ErrInvalidRecord = errors.New("datos clínicos inválidos")
	// ErrNotDraft indica que el registro ya no es un borrador: los registros
	// firmados son inmutables.
	ErrNotDraft = errors.New("el registro no está en borrador: los registros firmados no se modifican")
	// ErrAlreadySigned indica que se intentó firmar un registro ya firmado.
	ErrAlreadySigned = errors.New("el registro ya está firmado")
	// ErrOriginalNotSigned indica que se intentó aclarar un registro que todavía
	// no fue firmado. Primero se firma; después se corrige.
	ErrOriginalNotSigned = errors.New("el registro a corregir todavía no está firmado")
)

// Kind distingue una atención de una nota aclaratoria.
type Kind string

const (
	// KindEncounter es el registro de una atención.
	KindEncounter Kind = "encounter"
	// KindCorrection es una nota aclaratoria sobre otra atención.
	KindCorrection Kind = "correction"
)

// Record es un registro de la historia clínica. Un registro sin firmar está en
// borrador y es editable; uno firmado tiene SignedAt y EntryHash y es inmutable.
type Record struct {
	ID             int64
	PatientID      int64
	Kind           Kind
	ProfessionalID int64
	Content        string
	// CorrectsRecordID es el registro enmendado; cero cuando no corrige a nadie.
	CorrectsRecordID int64
	// Estructura de la corrección: qué decía / qué debía decir / motivo.
	PreviousText  string
	CorrectedText string
	Reason        string
	CreatedBy     int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// Sello de cierre; cero mientras el registro es borrador.
	SignedBy  int64
	SignedAt  time.Time
	ChainSeq  int64
	PrevHash  string
	EntryHash string
}

// Signed informa si el registro ya fue firmado y por lo tanto es inmutable.
func (r Record) Signed() bool { return !r.SignedAt.IsZero() }

// EncounterInput reúne los datos de alta de una atención. No incluye ninguna
// fecha: las marcas de tiempo las sella el servidor.
type EncounterInput struct {
	// PatientID es el paciente al que pertenece la atención.
	PatientID int64
	// ProfessionalID es el profesional responsable. Si es cero, se usa el actor.
	ProfessionalID int64
	// Content es el cuerpo clínico.
	Content string
}

// Service administra la historia clínica.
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

const recordColumns = `id, patient_id, kind, professional_id, content, corrects_record_id,
	previous_text, corrected_text, reason, created_by, created_at, updated_at,
	signed_by, signed_at, chain_seq, prev_hash, entry_hash`

// CreateEncounter registra una atención en borrador. La atención es aditiva:
// siempre agrega una fila nueva y nunca modifica una anterior.
func (s *Service) CreateEncounter(ctx context.Context, actorID int64, in EncounterInput) (Record, error) {
	if in.PatientID <= 0 {
		return Record{}, fmt.Errorf("%w: falta el paciente", ErrInvalidRecord)
	}
	professional := in.ProfessionalID
	if professional <= 0 {
		professional = actorID
	}
	if professional <= 0 {
		return Record{}, fmt.Errorf("%w: falta el profesional responsable", ErrInvalidRecord)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("iniciar la transacción de alta de atención: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO clinical_records (patient_id, kind, professional_id, content, created_by, created_at, updated_at)
		 VALUES (?, 'encounter', ?, ?, ?, ?, ?)`,
		in.PatientID, professional, strings.TrimSpace(in.Content), actorID, stamp(now), stamp(now))
	if err != nil {
		if isForeignKeyViolation(err) {
			return Record{}, fmt.Errorf("%w: el paciente indicado no existe", ErrInvalidRecord)
		}
		return Record{}, fmt.Errorf("crear la atención: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Record{}, fmt.Errorf("obtener el id de la atención creada: %w", err)
	}

	record := Record{
		ID:             id,
		PatientID:      in.PatientID,
		Kind:           KindEncounter,
		ProfessionalID: professional,
		Content:        strings.TrimSpace(in.Content),
		CreatedBy:      actorID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.audit(ctx, tx, actorID, "clinical.record.create", id, record); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("confirmar el alta de la atención: %w", err)
	}
	return record, nil
}

// UpdateDraft edita el cuerpo de un registro que todavía es un borrador. Es la
// única edición que la historia admite; sobre un registro firmado devuelve
// ErrNotDraft.
func (s *Service) UpdateDraft(ctx context.Context, actorID, id int64, content string) (Record, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if current.Signed() {
		return Record{}, ErrNotDraft
	}

	text := strings.TrimSpace(content)
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("iniciar la transacción de edición del borrador: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// El WHERE también exige borrador: si el registro se firmó entre la lectura
	// y la escritura, la fila no cambia y se informa el mismo error.
	res, err := tx.ExecContext(ctx,
		"UPDATE clinical_records SET content = ?, updated_at = ? WHERE id = ? AND signed_at IS NULL",
		text, stamp(now), id)
	if err != nil {
		return Record{}, fmt.Errorf("editar el borrador: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Record{}, fmt.Errorf("verificar la edición del borrador: %w", err)
	}
	if affected == 0 {
		return Record{}, ErrNotDraft
	}

	updated := current
	updated.Content = text
	updated.UpdatedAt = now
	if err := s.audit(ctx, tx, actorID, "clinical.record.update", id, updated); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("confirmar la edición del borrador: %w", err)
	}
	return updated, nil
}

// Sign cierra un borrador: sella quién y cuándo, y lo vuelve inmutable. Firma un
// registro ya firmado devuelve ErrAlreadySigned.
func (s *Service) Sign(ctx context.Context, actorID, id int64) (Record, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if current.Signed() {
		return Record{}, ErrAlreadySigned
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("iniciar la transacción de firma: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// El WHERE exige borrador: solo se firma una vez.
	res, err := tx.ExecContext(ctx,
		"UPDATE clinical_records SET signed_by = ?, signed_at = ?, updated_at = ? WHERE id = ? AND signed_at IS NULL",
		actorID, stamp(now), stamp(now), id)
	if err != nil {
		return Record{}, fmt.Errorf("firmar el registro: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Record{}, fmt.Errorf("verificar la firma: %w", err)
	}
	if affected == 0 {
		return Record{}, ErrAlreadySigned
	}

	signed := current
	signed.SignedBy = actorID
	signed.SignedAt = now
	signed.UpdatedAt = now
	if err := s.audit(ctx, tx, actorID, "clinical.record.sign", id, signed); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("confirmar la firma: %w", err)
	}
	return signed, nil
}

// CorrectionInput reúne los datos de una nota aclaratoria. El paciente no se
// pide: se toma del registro original, para que una aclaración no pueda quedar
// colgada de otro paciente.
type CorrectionInput struct {
	// PreviousText es qué decía el registro original.
	PreviousText string
	// CorrectedText es qué debía decir.
	CorrectedText string
	// Reason es por qué se corrige.
	Reason string
	// ProfessionalID es el profesional responsable. Si es cero, se usa el actor.
	ProfessionalID int64
}

// CreateCorrection agrega una nota aclaratoria que referencia al registro
// original por su id. No modifica el original: agrega una fila nueva. El
// original debe estar firmado (no se corrige un borrador) y la aclaración nace
// como borrador, sujeta al mismo ciclo de firma.
func (s *Service) CreateCorrection(ctx context.Context, actorID, correctsID int64, in CorrectionInput) (Record, error) {
	original, err := s.Get(ctx, correctsID)
	if err != nil {
		return Record{}, err
	}
	if !original.Signed() {
		return Record{}, ErrOriginalNotSigned
	}
	professional := in.ProfessionalID
	if professional <= 0 {
		professional = actorID
	}
	if professional <= 0 {
		return Record{}, fmt.Errorf("%w: falta el profesional responsable", ErrInvalidRecord)
	}

	previous := strings.TrimSpace(in.PreviousText)
	corrected := strings.TrimSpace(in.CorrectedText)
	reason := strings.TrimSpace(in.Reason)

	// La estructura de la corrección es obligatoria (Resolución 1995, art. 18).
	// Se valida acá y no solo en la base para devolver un error de dominio claro;
	// la base lo vuelve a exigir por si alguien escribe por otra vía.
	if previous == "" {
		return Record{}, fmt.Errorf("%w: la aclaración debe indicar qué decía el registro original", ErrInvalidRecord)
	}
	if corrected == "" {
		return Record{}, fmt.Errorf("%w: la aclaración debe indicar qué debía decir", ErrInvalidRecord)
	}
	if reason == "" {
		return Record{}, fmt.Errorf("%w: la aclaración debe indicar el motivo", ErrInvalidRecord)
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("iniciar la transacción de la aclaración: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO clinical_records
			(patient_id, kind, professional_id, content, corrects_record_id, previous_text, corrected_text, reason, created_by, created_at, updated_at)
		 VALUES (?, 'correction', ?, '', ?, ?, ?, ?, ?, ?, ?)`,
		original.PatientID, professional, correctsID, previous, corrected, reason, actorID, stamp(now), stamp(now))
	if err != nil {
		return Record{}, fmt.Errorf("crear la aclaración: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Record{}, fmt.Errorf("obtener el id de la aclaración: %w", err)
	}

	correction := Record{
		ID:               id,
		PatientID:        original.PatientID,
		Kind:             KindCorrection,
		ProfessionalID:   professional,
		CorrectsRecordID: correctsID,
		PreviousText:     previous,
		CorrectedText:    corrected,
		Reason:           reason,
		CreatedBy:        actorID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.audit(ctx, tx, actorID, "clinical.record.correct", id, correction); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("confirmar la aclaración: %w", err)
	}
	return correction, nil
}

// CorrectionsFor devuelve las aclaraciones que referencian a un registro, en
// orden de alta.
func (s *Service) CorrectionsFor(ctx context.Context, recordID int64) ([]Record, error) {
	return s.query(ctx,
		"SELECT "+recordColumns+" FROM clinical_records WHERE corrects_record_id = ? ORDER BY id", recordID)
}

// Get devuelve un registro por su identificador.
func (s *Service) Get(ctx context.Context, id int64) (Record, error) {
	rows, err := s.query(ctx, "SELECT "+recordColumns+" FROM clinical_records WHERE id = ?", id)
	if err != nil {
		return Record{}, err
	}
	if len(rows) == 0 {
		return Record{}, ErrRecordNotFound
	}
	return rows[0], nil
}

// TimelineForPatient devuelve la historia de un paciente en orden de alta: el
// original y su aclaración quedan contiguos y en el orden en que ocurrieron.
func (s *Service) TimelineForPatient(ctx context.Context, patientID int64) ([]Record, error) {
	if patientID <= 0 {
		return nil, fmt.Errorf("%w: falta el paciente", ErrInvalidRecord)
	}
	return s.query(ctx,
		"SELECT "+recordColumns+" FROM clinical_records WHERE patient_id = ? ORDER BY id", patientID)
}

func (s *Service) query(ctx context.Context, query string, args ...any) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar la historia clínica: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Record
	for rows.Next() {
		record, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func scanRecord(row interface{ Scan(dest ...any) error }) (Record, error) {
	var (
		record     Record
		kind       string
		correctsID sql.NullInt64
		createdAt  string
		updatedAt  string
		signedBy   sql.NullInt64
		signedAt   sql.NullString
		chainSeq   sql.NullInt64
		prevHash   sql.NullString
		entryHash  sql.NullString
	)
	if err := row.Scan(&record.ID, &record.PatientID, &kind, &record.ProfessionalID, &record.Content,
		&correctsID, &record.PreviousText, &record.CorrectedText, &record.Reason,
		&record.CreatedBy, &createdAt, &updatedAt, &signedBy, &signedAt,
		&chainSeq, &prevHash, &entryHash); err != nil {
		return Record{}, fmt.Errorf("leer un registro clínico: %w", err)
	}
	record.Kind = Kind(kind)
	if correctsID.Valid {
		record.CorrectsRecordID = correctsID.Int64
	}
	if signedBy.Valid {
		record.SignedBy = signedBy.Int64
	}
	if signedAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, signedAt.String); err == nil {
			record.SignedAt = t
		}
	}
	if chainSeq.Valid {
		record.ChainSeq = chainSeq.Int64
	}
	if prevHash.Valid {
		record.PrevHash = prevHash.String
	}
	if entryHash.Valid {
		record.EntryHash = entryHash.String
	}
	if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		record.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		record.UpdatedAt = t
	}
	return record, nil
}

// snapshot es la vista auditable de un registro. No incluye el cuerpo clínico
// completo para no duplicarlo en la bitácora; guarda su huella.
func snapshot(r Record) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"kind":%q,"professional_id":%d,"signed":%t,"content_hash":%q}`,
		r.ID, r.PatientID, r.Kind, r.ProfessionalID, r.Signed(), audit.HashState(r.Content))
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, record Record) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "clinical_record",
		EntityID:   fmt.Sprintf("%d", id),
		AfterHash:  audit.HashState(snapshot(record)),
		Details:    snapshot(record),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del registro clínico: %w", err)
	}
	return nil
}

// stamp formatea una marca de tiempo del servidor en UTC.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func isForeignKeyViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY")
}
