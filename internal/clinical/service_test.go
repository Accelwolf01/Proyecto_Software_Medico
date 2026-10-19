package clinical

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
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

// TestCorrectionReferencesOriginalAndLeavesItUntouched: corregir no es editar.
// La aclaración es un registro nuevo que apunta al original por su id; el
// original queda intacto y ambos se leen juntos.
func TestCorrectionReferencesOriginalAndLeavesItUntouched(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "elena")
	patientID := seedPatient(t, ctx, db, "Paciente Cinco")

	original, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "50 mg cada 12 h"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, original.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	correction, err := svc.CreateCorrection(ctx, userID, original.ID, CorrectionInput{
		PreviousText:  "50 mg cada 12 h",
		CorrectedText: "25 mg cada 12 h",
		Reason:        "error de transcripción",
	})
	if err != nil {
		t.Fatalf("crear la aclaración: %v", err)
	}
	if correction.Kind != KindCorrection {
		t.Errorf("kind = %q, se esperaba %q", correction.Kind, KindCorrection)
	}
	if correction.CorrectsRecordID != original.ID {
		t.Errorf("corrects_record_id = %d, se esperaba %d", correction.CorrectsRecordID, original.ID)
	}
	if correction.PatientID != patientID {
		t.Errorf("patient_id = %d, se esperaba el del original %d", correction.PatientID, patientID)
	}
	if correction.Signed() {
		t.Error("la aclaración nació firmada: debía nacer en borrador")
	}

	reloaded, err := svc.Get(ctx, original.ID)
	if err != nil {
		t.Fatalf("leer el original: %v", err)
	}
	if reloaded.Content != "50 mg cada 12 h" {
		t.Errorf("el original cambió al corregirlo: %q", reloaded.Content)
	}

	corrections, err := svc.CorrectionsFor(ctx, original.ID)
	if err != nil {
		t.Fatalf("listar las aclaraciones: %v", err)
	}
	if len(corrections) != 1 || corrections[0].ID != correction.ID {
		t.Fatalf("aclaraciones inesperadas: %+v", corrections)
	}

	// Una atención todavía en borrador no se corrige: primero se firma.
	draft, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "borrador"})
	if err != nil {
		t.Fatalf("crear el borrador: %v", err)
	}
	if _, err := svc.CreateCorrection(ctx, userID, draft.ID, CorrectionInput{
		PreviousText: "a", CorrectedText: "b", Reason: "c",
	}); err != ErrOriginalNotSigned {
		t.Errorf("corregir un borrador devolvió %v, se esperaba ErrOriginalNotSigned", err)
	}
}

// TestCorrectionRequiresFullStructure: una corrección sin qué decía, sin qué
// debía decir o sin motivo no se guarda, y el error es de dominio (no un fallo
// crudo de la base).
func TestCorrectionRequiresFullStructure(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "fabio")
	patientID := seedPatient(t, ctx, db, "Paciente Seis")

	original, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "dato"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, original.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	cases := []struct {
		name string
		in   CorrectionInput
	}{
		{"sin qué decía", CorrectionInput{PreviousText: "", CorrectedText: "b", Reason: "c"}},
		{"sin qué debía decir", CorrectionInput{PreviousText: "a", CorrectedText: "", Reason: "c"}},
		{"sin motivo", CorrectionInput{PreviousText: "a", CorrectedText: "b", Reason: ""}},
		{"solo espacios", CorrectionInput{PreviousText: "   ", CorrectedText: "b", Reason: "c"}},
	}
	for _, tc := range cases {
		if _, err := svc.CreateCorrection(ctx, userID, original.ID, tc.in); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: err = %v, se esperaba ErrInvalidRecord", tc.name, err)
		}
	}

	corrections, err := svc.CorrectionsFor(ctx, original.ID)
	if err != nil {
		t.Fatalf("listar las aclaraciones: %v", err)
	}
	if len(corrections) != 0 {
		t.Errorf("se guardaron %d aclaraciones incompletas", len(corrections))
	}
}

// TestSignedRecordsRejectEveryServiceMutation cierra la puerta del servicio:
// una atención firmada no se edita ni se vuelve a firmar, y una aclaración
// firmada tampoco. El original conserva su contenido tras el intento.
func TestSignedRecordsRejectEveryServiceMutation(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "tomas")
	patientID := seedPatient(t, ctx, db, "Paciente Seis")

	encounter, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "dosis original"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}
	if _, err := svc.UpdateDraft(ctx, userID, encounter.ID, "dosis alterada"); !errors.Is(err, ErrNotDraft) {
		t.Errorf("editar una atención firmada devolvió %v, se esperaba ErrNotDraft", err)
	}
	reloaded, err := svc.Get(ctx, encounter.ID)
	if err != nil {
		t.Fatalf("releer la atención: %v", err)
	}
	if reloaded.Content != "dosis original" {
		t.Errorf("el contenido firmado cambió: %q", reloaded.Content)
	}
	if _, err := svc.Sign(ctx, userID, encounter.ID); !errors.Is(err, ErrAlreadySigned) {
		t.Errorf("firmar dos veces devolvió %v, se esperaba ErrAlreadySigned", err)
	}

	correction, err := svc.CreateCorrection(ctx, userID, encounter.ID, CorrectionInput{
		PreviousText:  "dosis original",
		CorrectedText: "dosis correcta",
		Reason:        "error de transcripción",
	})
	if err != nil {
		t.Fatalf("crear la aclaración: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, correction.ID); err != nil {
		t.Fatalf("firmar la aclaración: %v", err)
	}
	if _, err := svc.UpdateDraft(ctx, userID, correction.ID, "texto alterado"); !errors.Is(err, ErrNotDraft) {
		t.Errorf("editar una aclaración firmada devolvió %v, se esperaba ErrNotDraft", err)
	}
	if _, err := svc.Sign(ctx, userID, correction.ID); !errors.Is(err, ErrAlreadySigned) {
		t.Errorf("firmar dos veces la aclaración devolvió %v, se esperaba ErrAlreadySigned", err)
	}
}

// TestSignPopulatesChainFieldsAndLeavesDraftEmpty: un borrador no lleva
// encadenamiento (las tres columnas vacías); al firmar se sella una posición
// global (chain_seq), la huella canónica (entry_hash) y el predecesor en cadena
// (prev_hash). La huella es hex SHA-256 del contenido firmado.
func TestSignPopulatesChainFieldsAndLeavesDraftEmpty(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "graciela")
	patientID := seedPatient(t, ctx, db, "Paciente Siete")

	draft, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "borrador"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	drafted, err := svc.Get(ctx, draft.ID)
	if err != nil {
		t.Fatalf("leer el borrador: %v", err)
	}
	if drafted.ChainSeq != 0 || drafted.PrevHash != "" || drafted.EntryHash != "" {
		t.Errorf("un borrador debe tener cadena vacía: %+v", drafted)
	}

	signed, err := svc.Sign(ctx, userID, draft.ID)
	if err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}
	if signed.ChainSeq == 0 {
		t.Error("un registro firmado debe tener una posición en cadena")
	}
	if signed.EntryHash == "" {
		t.Error("un registro firmado debe llevar su huella canónica")
	}

	// Independiente de Sign: re-calculamos la huella desde el contenido y comparamos.
	sum := sha256.Sum256([]byte(canonicalEntry(signed)))
	if got, want := hex.EncodeToString(sum[:]), signed.EntryHash; got != want {
		t.Errorf("entry_hash = %q, se esperaba %q", signed.EntryHash, want)
	}

	if err := svc.VerifyIntegrity(ctx, signed.ID); err != nil {
		t.Errorf("un registro recién firmado no debería fallar la verificación: %v", err)
	}

	reloaded, err := svc.Get(ctx, draft.ID)
	if err != nil {
		t.Fatalf("releer la atención firmada: %v", err)
	}
	if reloaded.ChainSeq != signed.ChainSeq || reloaded.PrevHash != signed.PrevHash || reloaded.EntryHash != signed.EntryHash {
		t.Errorf("la lectura del firmado difiere de lo devuelto por Sign")
	}
}

// TestVerifyIntegrityDetectsOutOfAppEdit: un registro firmado sano pasa la
// verificación; al editar su contenido por fuera de la aplicación (sin pasar por
// Sign) la huella guardada queda desactualizada y VerifyIntegrity lo detecta.
func TestVerifyIntegrityDetectsOutOfAppEdit(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "hugo")
	patientID := seedPatient(t, ctx, db, "Paciente Ocho")

	rec, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "dosis correcta"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	signed, err := svc.Sign(ctx, userID, rec.ID)
	if err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	if err := svc.VerifyIntegrity(ctx, signed.ID); err != nil {
		t.Errorf("un registro firmado no debería fallar: %v", err)
	}

	// Edición por fuera de la aplicación: se quita el guard de inmutabilidad de la
	// base (como haría quien edita el archivo por fuera) y se cambia el cuerpo
	// clínico sin pasar por Sign. La huella guardada queda desactualizada.
	dropSignedRecordGuard(t, ctx, db)
	if _, err := db.ExecContext(ctx, "UPDATE clinical_records SET content = ? WHERE id = ?", "dosis alterada", rec.ID); err != nil {
		t.Fatalf("alterar el contenido en la base: %v", err)
	}

	if err := svc.VerifyIntegrity(ctx, rec.ID); !errors.Is(err, ErrRecordTampered) {
		t.Errorf("err = %v, se esperaba ErrRecordTampered al editar por fuera de la app", err)
	}
}

// TestVerifyIntegrityChecksChainLinkage: una corrección firmada enlaza su huella
// (prev_hash) con la del original; ambos pasan mientras la cadena está intacta, y
// romper el enlace detecta la alteración.
func TestVerifyIntegrityChecksChainLinkage(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "iris")
	patientID := seedPatient(t, ctx, db, "Paciente Nueve")

	original, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "50 mg cada 12 h"})
	if err != nil {
		t.Fatalf("crear la atención original: %v", err)
	}
	original, err = svc.Sign(ctx, userID, original.ID)
	if err != nil {
		t.Fatalf("firmar la atención original: %v", err)
	}

	correction, err := svc.CreateCorrection(ctx, userID, original.ID, CorrectionInput{
		PreviousText:  "50 mg cada 12 h",
		CorrectedText: "25 mg cada 12 h",
		Reason:        "error de transcripción",
	})
	if err != nil {
		t.Fatalf("crear la aclaración: %v", err)
	}
	correctionSigned, err := svc.Sign(ctx, userID, correction.ID)
	if err != nil {
		t.Fatalf("firmar la aclaración: %v", err)
	}

	// El hijo apunta a la huella del padre.
	if correctionSigned.ChainSeq == 0 || correctionSigned.PrevHash == "" {
		t.Errorf("una corrección firmada debe llevar posición y predecesor: %+v", correctionSigned)
	}
	if correctionSigned.PrevHash != original.EntryHash {
		t.Errorf("prev_hash = %q, se esperaba la huella del padre %q", correctionSigned.PrevHash, original.EntryHash)
	}

	// La cadena intacta no falla para ninguno de los dos registros.
	for _, id := range []int64{original.ID, correctionSigned.ID} {
		if err := svc.VerifyIntegrity(ctx, id); err != nil {
			t.Errorf("registro %d no debería fallar: %v", id, err)
		}
	}

	// Corrompemos el enlace de la cadena del hijo (edición por fuera de la app): se
	// quita el guard de inmutabilidad y se cambia prev_hash sin tocar su contenido
	// ni su huella propia.
	dropSignedRecordGuard(t, ctx, db)
	if _, err := db.ExecContext(ctx, "UPDATE clinical_records SET prev_hash = ? WHERE id = ?", "deadbeef", correction.ID); err != nil {
		t.Fatalf("corromper el enlace de la cadena: %v", err)
	}
	if err := svc.VerifyIntegrity(ctx, correction.ID); !errors.Is(err, ErrRecordTampered) {
		t.Errorf("err = %v, se esperaba ErrRecordTampered al romper el enlace de la cadena", err)
	}
}

// dropSignedRecordGuard elimina el trigger que impide modificar un registro
// firmado. Simula una edición hecha por fuera de la aplicación —que sorteó también
// la barrera de la base— para comprobar que VerifyIntegrity detecta la alteración
// por sí solo, sin depender de la inmutabilidad a nivel de base.
func dropSignedRecordGuard(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(ctx, "DROP TRIGGER clinical_records_no_update_signed"); err != nil {
		t.Fatalf("no se pudo quitar el guard de inmutabilidad: %v", err)
	}
}
