package patients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// Errores de las autorizaciones.
var (
	// ErrAuthorizationNotFound indica que no existe la autorización indicada.
	ErrAuthorizationNotFound = errors.New("la autorización no existe")
	// ErrInvalidAuthorization indica datos de autorización inválidos.
	ErrInvalidAuthorization = errors.New("datos de autorización inválidos")
	// ErrAlreadyRevoked indica que la autorización ya estaba revocada.
	ErrAlreadyRevoked = errors.New("la autorización ya estaba revocada")
)

// Medios de captura de una autorización. El medio forma parte de la prueba:
// indica cómo se obtuvo la aceptación del titular.
const (
	// MediumPaper es una autorización firmada en papel.
	MediumPaper = "papel"
	// MediumDigitalSigned es una autorización con firma digital.
	MediumDigitalSigned = "digital_firmado"
	// MediumOnScreen es una aceptación en pantalla.
	MediumOnScreen = "en_pantalla"
)

// validMediums es el conjunto de medios admitidos.
var validMediums = map[string]bool{
	MediumPaper:         true,
	MediumDigitalSigned: true,
	MediumOnScreen:      true,
}

// DataAuthorization es una autorización de tratamiento de datos personales.
//
// Es prueba legal: una vez registrada es inmutable. Solo puede revocarse, y la
// revocación queda en un registro aparte.
type DataAuthorization struct {
	ID             int64
	PatientID      int64
	PolicyVersion  string
	PolicyText     string
	PolicyTextHash string
	Medium         string
	AcceptedOn     string
	RegisteredBy   int64
	CreatedAt      time.Time
	RevokedAt      time.Time
	RevokeReason   string
}

// Revoked informa si la autorización fue revocada.
func (a DataAuthorization) Revoked() bool { return !a.RevokedAt.IsZero() }

// DataAuthorizationInput reúne los datos para registrar una autorización.
type DataAuthorizationInput struct {
	PatientID     int64
	PolicyVersion string
	PolicyText    string
	Medium        string
	AcceptedOn    string
}

// Revocation es el registro inmutable de una revocación.
type Revocation struct {
	ID              int64
	AuthorizationID int64
	PatientID       int64
	Reason          string
	RevokedBy       int64
	RevokedAt       time.Time
}

// ThirdPartyAuthorization es la autorización que el titular otorga para que un
// tercero acceda a su información.
type ThirdPartyAuthorization struct {
	ID                 int64
	PatientID          int64
	ThirdPartyName     string
	ThirdPartyDocument string
	Relationship       string
	Scope              string
	PolicyVersion      string
	PolicyText         string
	PolicyTextHash     string
	Medium             string
	AcceptedOn         string
	RegisteredBy       int64
	CreatedAt          time.Time
	RevokedAt          time.Time
	RevokeReason       string
}

// Revoked informa si la autorización de terceros fue revocada.
func (a ThirdPartyAuthorization) Revoked() bool { return !a.RevokedAt.IsZero() }

// ThirdPartyInput reúne los datos para registrar una autorización de terceros.
type ThirdPartyInput struct {
	PatientID          int64
	ThirdPartyName     string
	ThirdPartyDocument string
	Relationship       string
	Scope              string
	PolicyVersion      string
	PolicyText         string
	Medium             string
	AcceptedOn         string
}

const dataAuthColumns = `a.id, a.patient_id, a.policy_version, a.policy_text, a.policy_text_hash,
	a.medium, a.accepted_on, a.registered_by, a.created_at, r.revoked_at, r.reason`

const thirdPartyColumns = `a.id, a.patient_id, a.third_party_name, a.third_party_document, a.relationship,
	a.scope, a.policy_version, a.policy_text, a.policy_text_hash, a.medium, a.accepted_on,
	a.registered_by, a.created_at, r.revoked_at, r.reason`

// RecordDataAuthorization registra la autorización de tratamiento de datos. El
// texto aceptado se guarda completo y con su hash, junto con el medio, quién lo
// capturó y la marca de tiempo del servidor.
func (s *Service) RecordDataAuthorization(ctx context.Context, actorID int64, in DataAuthorizationInput) (DataAuthorization, error) {
	policyText := strings.TrimSpace(in.PolicyText)
	version := strings.TrimSpace(in.PolicyVersion)
	medium := strings.TrimSpace(in.Medium)
	if policyText == "" || version == "" {
		return DataAuthorization{}, fmt.Errorf("%w: el texto y la versión de la política son obligatorios", ErrInvalidAuthorization)
	}
	if !validMediums[medium] {
		return DataAuthorization{}, fmt.Errorf("%w: medio de captura desconocido %q", ErrInvalidAuthorization, in.Medium)
	}
	acceptedOn, err := normalizeAcceptedOn(in.AcceptedOn)
	if err != nil {
		return DataAuthorization{}, err
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return DataAuthorization{}, err
	}

	now := s.now()
	hash := audit.HashState(policyText)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DataAuthorization{}, fmt.Errorf("iniciar la transacción de la autorización: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO data_authorizations (patient_id, policy_version, policy_text, policy_text_hash, medium, accepted_on, registered_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		in.PatientID, version, policyText, hash, medium, acceptedOn, actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return DataAuthorization{}, fmt.Errorf("registrar la autorización: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return DataAuthorization{}, fmt.Errorf("obtener el id de la autorización: %w", err)
	}

	auth := DataAuthorization{
		ID: id, PatientID: in.PatientID, PolicyVersion: version, PolicyText: policyText,
		PolicyTextHash: hash, Medium: medium, AcceptedOn: acceptedOn, RegisteredBy: actorID, CreatedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.data_authorization.record", "data_authorization", id, "", authState(auth)); err != nil {
		return DataAuthorization{}, err
	}
	if err := tx.Commit(); err != nil {
		return DataAuthorization{}, fmt.Errorf("confirmar la autorización: %w", err)
	}
	return auth, nil
}

// RevokeDataAuthorization revoca una autorización sin borrarla: la fila original
// queda intacta y la revocación se registra aparte.
func (s *Service) RevokeDataAuthorization(ctx context.Context, actorID, authorizationID int64, reason string) (Revocation, error) {
	auth, err := s.dataAuthorization(ctx, authorizationID)
	if err != nil {
		return Revocation{}, err
	}
	if auth.Revoked() {
		return Revocation{}, ErrAlreadyRevoked
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Revocation{}, fmt.Errorf("iniciar la transacción de revocación: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO data_authorization_revocations (authorization_id, patient_id, reason, revoked_by, revoked_at)
		 VALUES (?, ?, ?, ?, ?)`,
		authorizationID, auth.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return Revocation{}, ErrAlreadyRevoked
		}
		return Revocation{}, fmt.Errorf("registrar la revocación: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Revocation{}, fmt.Errorf("obtener el id de la revocación: %w", err)
	}

	rev := Revocation{ID: id, AuthorizationID: authorizationID, PatientID: auth.PatientID, Reason: strings.TrimSpace(reason), RevokedBy: actorID, RevokedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.data_authorization.revoke", "data_authorization", authorizationID, authState(auth), revState(rev)); err != nil {
		return Revocation{}, err
	}
	if err := tx.Commit(); err != nil {
		return Revocation{}, fmt.Errorf("confirmar la revocación: %w", err)
	}
	return rev, nil
}

// DataAuthorizations devuelve todas las autorizaciones del paciente, vigentes y
// revocadas.
func (s *Service) DataAuthorizations(ctx context.Context, patientID int64) ([]DataAuthorization, error) {
	query := "SELECT " + dataAuthColumns + `
		FROM data_authorizations a
		LEFT JOIN data_authorization_revocations r ON r.authorization_id = a.id
		WHERE a.patient_id = ?
		ORDER BY a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las autorizaciones: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DataAuthorization
	for rows.Next() {
		var (
			auth       DataAuthorization
			createdAt  string
			revokedAt  sql.NullString
			revokeNote sql.NullString
		)
		if err := rows.Scan(&auth.ID, &auth.PatientID, &auth.PolicyVersion, &auth.PolicyText, &auth.PolicyTextHash,
			&auth.Medium, &auth.AcceptedOn, &auth.RegisteredBy, &createdAt, &revokedAt, &revokeNote); err != nil {
			return nil, fmt.Errorf("leer una autorización: %w", err)
		}
		auth.CreatedAt = parseTime(createdAt)
		if revokedAt.Valid {
			auth.RevokedAt = parseTime(revokedAt.String)
		}
		if revokeNote.Valid {
			auth.RevokeReason = revokeNote.String
		}
		out = append(out, auth)
	}
	return out, rows.Err()
}

// CurrentDataAuthorization devuelve la autorización vigente del paciente, si la
// hay. Una autorización revocada no cuenta como vigente.
func (s *Service) CurrentDataAuthorization(ctx context.Context, patientID int64) (DataAuthorization, bool, error) {
	query := "SELECT " + dataAuthColumns + `
		FROM data_authorizations a
		LEFT JOIN data_authorization_revocations r ON r.authorization_id = a.id
		WHERE a.patient_id = ? AND r.id IS NULL
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT 1`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return DataAuthorization{}, false, fmt.Errorf("consultar la autorización vigente: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return DataAuthorization{}, false, err
		}
		return DataAuthorization{}, false, nil
	}
	var (
		auth       DataAuthorization
		createdAt  string
		revokedAt  sql.NullString
		revokeNote sql.NullString
	)
	if err := rows.Scan(&auth.ID, &auth.PatientID, &auth.PolicyVersion, &auth.PolicyText, &auth.PolicyTextHash,
		&auth.Medium, &auth.AcceptedOn, &auth.RegisteredBy, &createdAt, &revokedAt, &revokeNote); err != nil {
		return DataAuthorization{}, false, fmt.Errorf("leer la autorización vigente: %w", err)
	}
	auth.CreatedAt = parseTime(createdAt)
	return auth, true, rows.Err()
}

// RecordThirdPartyAuthorization registra la autorización que el titular otorga
// para que un tercero acceda a su información.
func (s *Service) RecordThirdPartyAuthorization(ctx context.Context, actorID int64, in ThirdPartyInput) (ThirdPartyAuthorization, error) {
	name := strings.TrimSpace(in.ThirdPartyName)
	policyText := strings.TrimSpace(in.PolicyText)
	version := strings.TrimSpace(in.PolicyVersion)
	medium := strings.TrimSpace(in.Medium)
	if name == "" {
		return ThirdPartyAuthorization{}, fmt.Errorf("%w: el nombre del tercero es obligatorio", ErrInvalidAuthorization)
	}
	if policyText == "" || version == "" {
		return ThirdPartyAuthorization{}, fmt.Errorf("%w: el texto y la versión de la política son obligatorios", ErrInvalidAuthorization)
	}
	if !validMediums[medium] {
		return ThirdPartyAuthorization{}, fmt.Errorf("%w: medio de captura desconocido %q", ErrInvalidAuthorization, in.Medium)
	}
	acceptedOn, err := normalizeAcceptedOn(in.AcceptedOn)
	if err != nil {
		return ThirdPartyAuthorization{}, err
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return ThirdPartyAuthorization{}, err
	}

	now := s.now()
	hash := audit.HashState(policyText)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("iniciar la transacción de la autorización de terceros: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO third_party_authorizations (patient_id, third_party_name, third_party_document, relationship, scope,
			policy_version, policy_text, policy_text_hash, medium, accepted_on, registered_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.PatientID, name, strings.TrimSpace(in.ThirdPartyDocument), strings.TrimSpace(in.Relationship), strings.TrimSpace(in.Scope),
		version, policyText, hash, medium, acceptedOn, actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("registrar la autorización de terceros: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("obtener el id de la autorización de terceros: %w", err)
	}

	auth := ThirdPartyAuthorization{
		ID: id, PatientID: in.PatientID, ThirdPartyName: name, ThirdPartyDocument: strings.TrimSpace(in.ThirdPartyDocument),
		Relationship: strings.TrimSpace(in.Relationship), Scope: strings.TrimSpace(in.Scope),
		PolicyVersion: version, PolicyText: policyText, PolicyTextHash: hash, Medium: medium,
		AcceptedOn: acceptedOn, RegisteredBy: actorID, CreatedAt: now,
	}
	if err := s.auditAuth(ctx, tx, actorID, "patient.third_party.record", "third_party_authorization", id, "", thirdPartyState(auth)); err != nil {
		return ThirdPartyAuthorization{}, err
	}
	if err := tx.Commit(); err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("confirmar la autorización de terceros: %w", err)
	}
	return auth, nil
}

// RevokeThirdPartyAuthorization revoca una autorización de terceros sin borrarla.
func (s *Service) RevokeThirdPartyAuthorization(ctx context.Context, actorID, authorizationID int64, reason string) (Revocation, error) {
	auth, err := s.thirdPartyAuthorization(ctx, authorizationID)
	if err != nil {
		return Revocation{}, err
	}
	if auth.Revoked() {
		return Revocation{}, ErrAlreadyRevoked
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Revocation{}, fmt.Errorf("iniciar la transacción de revocación: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO third_party_authorization_revocations (authorization_id, patient_id, reason, revoked_by, revoked_at)
		 VALUES (?, ?, ?, ?, ?)`,
		authorizationID, auth.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return Revocation{}, ErrAlreadyRevoked
		}
		return Revocation{}, fmt.Errorf("registrar la revocación de terceros: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Revocation{}, fmt.Errorf("obtener el id de la revocación de terceros: %w", err)
	}

	rev := Revocation{ID: id, AuthorizationID: authorizationID, PatientID: auth.PatientID, Reason: strings.TrimSpace(reason), RevokedBy: actorID, RevokedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.third_party.revoke", "third_party_authorization", authorizationID, thirdPartyState(auth), revState(rev)); err != nil {
		return Revocation{}, err
	}
	if err := tx.Commit(); err != nil {
		return Revocation{}, fmt.Errorf("confirmar la revocación de terceros: %w", err)
	}
	return rev, nil
}

// ThirdPartyAuthorizations devuelve las autorizaciones de terceros del paciente.
func (s *Service) ThirdPartyAuthorizations(ctx context.Context, patientID int64) ([]ThirdPartyAuthorization, error) {
	query := "SELECT " + thirdPartyColumns + `
		FROM third_party_authorizations a
		LEFT JOIN third_party_authorization_revocations r ON r.authorization_id = a.id
		WHERE a.patient_id = ?
		ORDER BY a.created_at, a.id`
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar las autorizaciones de terceros: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ThirdPartyAuthorization
	for rows.Next() {
		auth, err := scanThirdParty(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, auth)
	}
	return out, rows.Err()
}

func (s *Service) dataAuthorization(ctx context.Context, id int64) (DataAuthorization, error) {
	query := "SELECT " + dataAuthColumns + `
		FROM data_authorizations a
		LEFT JOIN data_authorization_revocations r ON r.authorization_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return DataAuthorization{}, fmt.Errorf("consultar la autorización: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return DataAuthorization{}, err
		}
		return DataAuthorization{}, ErrAuthorizationNotFound
	}
	var (
		auth       DataAuthorization
		createdAt  string
		revokedAt  sql.NullString
		revokeNote sql.NullString
	)
	if err := rows.Scan(&auth.ID, &auth.PatientID, &auth.PolicyVersion, &auth.PolicyText, &auth.PolicyTextHash,
		&auth.Medium, &auth.AcceptedOn, &auth.RegisteredBy, &createdAt, &revokedAt, &revokeNote); err != nil {
		return DataAuthorization{}, fmt.Errorf("leer la autorización: %w", err)
	}
	auth.CreatedAt = parseTime(createdAt)
	if revokedAt.Valid {
		auth.RevokedAt = parseTime(revokedAt.String)
	}
	if revokeNote.Valid {
		auth.RevokeReason = revokeNote.String
	}
	return auth, nil
}

func (s *Service) thirdPartyAuthorization(ctx context.Context, id int64) (ThirdPartyAuthorization, error) {
	query := "SELECT " + thirdPartyColumns + `
		FROM third_party_authorizations a
		LEFT JOIN third_party_authorization_revocations r ON r.authorization_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("consultar la autorización de terceros: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return ThirdPartyAuthorization{}, err
		}
		return ThirdPartyAuthorization{}, ErrAuthorizationNotFound
	}
	return scanThirdParty(rows)
}

func scanThirdParty(row interface{ Scan(dest ...any) error }) (ThirdPartyAuthorization, error) {
	var (
		auth       ThirdPartyAuthorization
		createdAt  string
		revokedAt  sql.NullString
		revokeNote sql.NullString
	)
	if err := row.Scan(&auth.ID, &auth.PatientID, &auth.ThirdPartyName, &auth.ThirdPartyDocument, &auth.Relationship,
		&auth.Scope, &auth.PolicyVersion, &auth.PolicyText, &auth.PolicyTextHash, &auth.Medium, &auth.AcceptedOn,
		&auth.RegisteredBy, &createdAt, &revokedAt, &revokeNote); err != nil {
		return ThirdPartyAuthorization{}, fmt.Errorf("leer una autorización de terceros: %w", err)
	}
	auth.CreatedAt = parseTime(createdAt)
	if revokedAt.Valid {
		auth.RevokedAt = parseTime(revokedAt.String)
	}
	if revokeNote.Valid {
		auth.RevokeReason = revokeNote.String
	}
	return auth, nil
}

// requirePatient verifica que exista el paciente antes de registrar una
// autorización.
func (s *Service) requirePatient(ctx context.Context, patientID int64) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM patients WHERE id = ?", patientID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPatientNotFound
		}
		return fmt.Errorf("comprobar el paciente de la autorización: %w", err)
	}
	return nil
}

func (s *Service) auditAuth(ctx context.Context, tx *sql.Tx, actorID int64, action, entityType string, entityID int64, beforeHash, afterState string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   fmt.Sprintf("%d", entityID),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(afterState),
		Details:    afterState,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la autorización: %w", err)
	}
	return nil
}

// normalizeAcceptedOn valida la fecha en que el titular aceptó. Es opcional: si
// viene, debe estar en formato YYYY-MM-DD.
func normalizeAcceptedOn(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", value); err != nil {
		return "", fmt.Errorf("%w: la fecha de aceptación debe ser YYYY-MM-DD", ErrInvalidAuthorization)
	}
	return value, nil
}

func parseTime(value string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	return time.Time{}
}

func authState(a DataAuthorization) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"policy_version":%q,"policy_text_hash":%q,"medium":%q,"accepted_on":%q,"registered_by":%d}`,
		a.ID, a.PatientID, a.PolicyVersion, a.PolicyTextHash, a.Medium, a.AcceptedOn, a.RegisteredBy)
}

func thirdPartyState(a ThirdPartyAuthorization) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"third_party_name":%q,"scope":%q,"policy_version":%q,"policy_text_hash":%q,"medium":%q,"registered_by":%d}`,
		a.ID, a.PatientID, a.ThirdPartyName, a.Scope, a.PolicyVersion, a.PolicyTextHash, a.Medium, a.RegisteredBy)
}

func revState(r Revocation) string {
	return fmt.Sprintf(`{"authorization_id":%d,"patient_id":%d,"revoked_by":%d}`, r.AuthorizationID, r.PatientID, r.RevokedBy)
}
