package clinical

import (
	"errors"
	"testing"
)

// TestVerifyAllIntegrityAcceptsCleanChain: con registros sanos el barrido no
// encuentra nada y devuelve cuántos registros sellados revisó.
func TestVerifyAllIntegrityAcceptsCleanChain(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "ana")
	patientID := seedPatient(t, ctx, db, "Paciente Uno")

	enc, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "consulta"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, enc.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	checked, err := svc.VerifyAllIntegrity(ctx)
	if err != nil {
		t.Fatalf("un barrido sobre datos sanos no debía fallar: %v", err)
	}
	if checked == 0 {
		t.Error("el barrido no revisó ningún registro sellado")
	}
}

// TestVerifyAllIntegrityDetectsOutOfAppEdit: quitar el disparador de
// inmutabilidad y alterar el contenido de un registro firmado hace que el
// barrido completo lo detecte.
func TestVerifyAllIntegrityDetectsOutOfAppEdit(t *testing.T) {
	ctx, db, svc := newClinicalService(t)
	userID := seedUser(t, ctx, db, "ana")
	patientID := seedPatient(t, ctx, db, "Paciente Uno")

	enc, err := svc.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "dosis 50 mg"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := svc.Sign(ctx, userID, enc.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	// Edición por fuera de la aplicación: se salta el disparador de inmutabilidad
	// para poder alterar el contenido del registro firmado.
	dropSignedRecordGuard(t, ctx, db)
	if _, err := db.ExecContext(ctx, "UPDATE clinical_records SET content = 'dosis 500 mg' WHERE id = ?", enc.ID); err != nil {
		t.Fatalf("no se pudo simular la edición externa: %v", err)
	}

	if _, err := svc.VerifyAllIntegrity(ctx); !errors.Is(err, ErrRecordTampered) {
		t.Fatalf("err = %v, se esperaba ErrRecordTampered", err)
	}
}
