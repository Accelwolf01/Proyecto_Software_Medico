package patients_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

func newAuthServices(t *testing.T) (context.Context, *sql.DB, *patients.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	auditor := audit.NewWriter(db)
	return ctx, db, patients.NewService(db, fields.NewService(db, auditor), auditor)
}

func newPatient(t *testing.T, ctx context.Context, svc *patients.Service) patients.Patient {
	t.Helper()
	p, err := svc.Create(ctx, 0, patients.Input{FullName: "Ana María Ríos", DocumentNumber: "10203040"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	return p
}

// newActor inserta un usuario real: la bitácora referencia a users, así que las
// autorizaciones deben registrarse con un actor existente.
func newActor(t *testing.T, ctx context.Context, db *sql.DB) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		"secretaria", "Secretaría", "hash", "2026-10-17T00:00:00Z", "2026-10-17T00:00:00Z")
	if err != nil {
		t.Fatalf("crear usuario: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del usuario: %v", err)
	}
	return id
}

// TestRecordDataAuthorizationStoresProof verifica que la autorización guarde la
// prueba legal completa: la versión exacta del texto aceptado, el hash de ese
// texto, el medio de captura y quién y cuándo la registró.
func TestRecordDataAuthorizationStoresProof(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	const policyText = "Autorizo el tratamiento de mis datos personales conforme a la política v1."
	auth, err := svc.RecordDataAuthorization(ctx, actor, patients.DataAuthorizationInput{
		PatientID:     patient.ID,
		PolicyVersion: "v1",
		PolicyText:    policyText,
		Medium:        patients.MediumOnScreen,
		AcceptedOn:    "2026-10-17",
	})
	if err != nil {
		t.Fatalf("registrar la autorización: %v", err)
	}
	if auth.PolicyVersion != "v1" || auth.PolicyText != policyText {
		t.Errorf("no se guardó el texto y la versión aceptados: %+v", auth)
	}
	if auth.PolicyTextHash == "" || auth.PolicyTextHash == policyText {
		t.Errorf("el hash del texto no se calculó: %q", auth.PolicyTextHash)
	}
	if auth.RegisteredBy != actor {
		t.Errorf("no se registró quién capturó la autorización: %d", auth.RegisteredBy)
	}
	if auth.CreatedAt.IsZero() {
		t.Error("no se selló la fecha de registro en el servidor")
	}
}

// TestDataAuthorizationCannotBeUpdatedOrDeleted es la prueba negativa
// obligatoria: una autorización registrada es prueba legal; no puede editarse ni
// borrarse, solo revocarse dejando el registro original intacto.
func TestDataAuthorizationCannotBeUpdatedOrDeleted(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	auth, err := svc.RecordDataAuthorization(ctx, actor, patients.DataAuthorizationInput{
		PatientID:     patient.ID,
		PolicyVersion: "v1",
		PolicyText:    "Texto aceptado.",
		Medium:        patients.MediumPaper,
	})
	if err != nil {
		t.Fatalf("registrar la autorización: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE data_authorizations SET policy_version = 'v2' WHERE id = ?", auth.ID); err == nil {
		t.Error("se pudo modificar una autorización registrada")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM data_authorizations WHERE id = ?", auth.ID); err == nil {
		t.Error("se pudo borrar una autorización registrada")
	}

	// La fila sigue ahí, intacta.
	got, err := svc.DataAuthorizations(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer autorizaciones: %v", err)
	}
	if len(got) != 1 || got[0].PolicyVersion != "v1" {
		t.Fatalf("la autorización cambió o desapareció: %+v", got)
	}
}

func TestRevokeDataAuthorizationKeepsOriginalAndExcludesItFromCurrent(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	auth, err := svc.RecordDataAuthorization(ctx, actor, patients.DataAuthorizationInput{
		PatientID:     patient.ID,
		PolicyVersion: "v1",
		PolicyText:    "Texto aceptado.",
		Medium:        patients.MediumPaper,
	})
	if err != nil {
		t.Fatalf("registrar la autorización: %v", err)
	}
	if _, err := svc.RevokeDataAuthorization(ctx, actor, auth.ID, "El titular retiró el consentimiento."); err != nil {
		t.Fatalf("revocar la autorización: %v", err)
	}

	_, inForce, err := svc.CurrentDataAuthorization(ctx, patient.ID)
	if err != nil {
		t.Fatalf("consultar la autorización vigente: %v", err)
	}
	if inForce {
		t.Error("una autorización revocada sigue figurando como vigente")
	}

	list, err := svc.DataAuthorizations(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer autorizaciones: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("la revocación debería conservar el registro original: %d filas", len(list))
	}
	if list[0].RevokedAt.IsZero() {
		t.Error("no se registró la fecha de revocación")
	}

	// La revocación tampoco puede editarse ni borrarse.
	if _, err := db.ExecContext(ctx, "DELETE FROM data_authorization_revocations WHERE authorization_id = ?", auth.ID); err == nil {
		t.Error("se pudo borrar una revocación registrada")
	}
}

func TestRecordThirdPartyAuthorization(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	auth, err := svc.RecordThirdPartyAuthorization(ctx, actor, patients.ThirdPartyInput{
		PatientID:          patient.ID,
		ThirdPartyName:     "Carlos Pérez",
		ThirdPartyDocument: "55667788",
		Relationship:       "Hijo",
		Scope:              "Resultados de laboratorio",
		PolicyVersion:      "v1",
		PolicyText:         "El titular autoriza el acceso a Carlos Pérez.",
		Medium:             patients.MediumOnScreen,
	})
	if err != nil {
		t.Fatalf("registrar la autorización de terceros: %v", err)
	}
	if auth.ThirdPartyName != "Carlos Pérez" || auth.Scope != "Resultados de laboratorio" {
		t.Errorf("datos mal guardados: %+v", auth)
	}
	if _, err := svc.RevokeThirdPartyAuthorization(ctx, actor, auth.ID, "Revocada por el titular."); err != nil {
		t.Fatalf("revocar la autorización de terceros: %v", err)
	}
}
