package clinical

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// fixedNow es el reloj de las pruebas: fijo y en UTC, para que los sellos
// temporales sean verificables.
var fixedNow = time.Date(2026, 10, 17, 15, 4, 5, 123000000, time.UTC)

func newClinicalService(t *testing.T) (context.Context, *sql.DB, *Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "clinical.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	svc := NewService(db, audit.NewWriter(db))
	svc.now = func() time.Time { return fixedNow }
	return ctx, db, svc
}

func seedUser(t *testing.T, ctx context.Context, db *sql.DB, username string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		username, "Profesional "+username, "hash", stamp(fixedNow), stamp(fixedNow))
	if err != nil {
		t.Fatalf("no se pudo sembrar el usuario: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id del usuario: %v", err)
	}
	return id
}

func seedPatient(t *testing.T, ctx context.Context, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES (?, ?, ?)",
		name, stamp(fixedNow), stamp(fixedNow))
	if err != nil {
		t.Fatalf("no se pudo sembrar el paciente: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id del paciente: %v", err)
	}
	return id
}

// TestCreateEncounterIsDraftWithServerTimestamp: una atención nueva nace en
// borrador y lleva el sello temporal del servidor, no una fecha del cliente.
func TestCreateEncounterIsDraftWithServerTimestamp(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "ana")
	patientID := seedPatient(t, ctx, db, "Paciente Uno")

	rec, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "  Dolor lumbar  "})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	if rec.ID == 0 {
		t.Error("la atención quedó sin identificador")
	}
	if rec.Signed() {
		t.Error("la atención nació firmada: debía nacer en borrador")
	}
	if rec.Kind != KindEncounter {
		t.Errorf("kind = %q, se esperaba %q", rec.Kind, KindEncounter)
	}
	if rec.Content != "Dolor lumbar" {
		t.Errorf("content = %q, se esperaba el texto recortado", rec.Content)
	}
	if rec.ProfessionalID != userID {
		t.Errorf("professional_id = %d, se esperaba el actor %d", rec.ProfessionalID, userID)
	}
	if !rec.CreatedAt.Equal(fixedNow) || !rec.UpdatedAt.Equal(fixedNow) {
		t.Errorf("sellos temporales = %v / %v, se esperaba el reloj del servidor %v", rec.CreatedAt, rec.UpdatedAt, fixedNow)
	}
	if rec.EntryHash != "" || rec.ChainSeq != 0 {
		t.Error("un borrador no debe tener encadenamiento por hash")
	}

	// La lectura posterior conserva lo mismo que devolvió el alta.
	loaded, err := svc.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("leer la atención: %v", err)
	}
	if loaded.ID != rec.ID || loaded.Content != rec.Content || loaded.Signed() {
		t.Errorf("la lectura difiere del alta: %+v", loaded)
	}
}

func TestGetUnknownRecordReturnsNotFound(t *testing.T) {
	ctx, _, svc := newClinicalService(t)
	if _, err := svc.Get(ctx, 9999); err != ErrRecordNotFound {
		t.Fatalf("err = %v, se esperaba ErrRecordNotFound", err)
	}
}

// TestTimelineForPatientOrdersByCreation: la línea de tiempo de un paciente
// devuelve sus registros en orden de alta.
func TestTimelineForPatientOrdersByCreation(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "beto")
	patientID := seedPatient(t, ctx, db, "Paciente Dos")
	otherPatient := seedPatient(t, ctx, db, "Paciente Tres")

	first, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "Primera"})
	if err != nil {
		t.Fatalf("crear la primera atención: %v", err)
	}
	second, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "Segunda"})
	if err != nil {
		t.Fatalf("crear la segunda atención: %v", err)
	}
	if _, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: otherPatient, Content: "Ajena"}); err != nil {
		t.Fatalf("crear la atención de otro paciente: %v", err)
	}

	timeline, err := svc.TimelineForPatient(ctx, patientID)
	if err != nil {
		t.Fatalf("leer la línea de tiempo: %v", err)
	}
	if len(timeline) != 2 {
		t.Fatalf("se esperaban 2 registros, se obtuvieron %d", len(timeline))
	}
	if timeline[0].ID != first.ID || timeline[1].ID != second.ID {
		t.Errorf("orden inesperado: %d, %d", timeline[0].ID, timeline[1].ID)
	}
}

// TestCreateEncounterRejectsUnknownPatient: sin paciente no hay atención; la
// clave foránea de la base lo impide.
func TestCreateEncounterRejectsUnknownPatient(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "carla")

	_, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: 424242, Content: "x"})
	if err == nil {
		t.Fatal("se aceptó una atención sobre un paciente inexistente")
	}
}

// TestDraftIsEditableAndSignClosesIt: un borrador se edita; al firmarlo queda
// sellado con quién y cuándo, y a partir de ahí ni se edita ni se vuelve a
// firmar.
func TestDraftIsEditableAndSignClosesIt(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "dora")
	patientID := seedPatient(t, ctx, db, "Paciente Cuatro")

	rec, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "original"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	edited, err := svc.UpdateDraft(ctx, userID, rec.ID, "texto corregido antes de firmar")
	if err != nil {
		t.Fatalf("editar el borrador: %v", err)
	}
	if edited.Content != "texto corregido antes de firmar" {
		t.Errorf("content = %q, se esperaba el texto editado", edited.Content)
	}
	if edited.Signed() {
		t.Error("editar el borrador lo firmó sin querer")
	}

	signed, err := svc.Sign(ctx, userID, rec.ID)
	if err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}
	if !signed.Signed() {
		t.Error("firmar no selló el registro")
	}
	if signed.SignedBy != userID {
		t.Errorf("signed_by = %d, se esperaba %d", signed.SignedBy, userID)
	}
	if !signed.SignedAt.Equal(fixedNow) {
		t.Errorf("signed_at = %v, se esperaba el reloj del servidor %v", signed.SignedAt, fixedNow)
	}

	if _, err := svc.UpdateDraft(ctx, userID, rec.ID, "ya no se puede"); err != ErrNotDraft {
		t.Errorf("editar un firmado devolvió %v, se esperaba ErrNotDraft", err)
	}
	if _, err := svc.Sign(ctx, userID, rec.ID); err != ErrAlreadySigned {
		t.Errorf("firmar dos veces devolvió %v, se esperaba ErrAlreadySigned", err)
	}

	loaded, err := svc.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("leer la atención firmada: %v", err)
	}
	if loaded.Content != "texto corregido antes de firmar" {
		t.Errorf("el contenido firmado cambió: %q", loaded.Content)
	}
}
