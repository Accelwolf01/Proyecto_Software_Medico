package patients_test

import (
	"errors"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// TestRecordAndListAllergy verifica que una alergia quede registrada como parte
// de la historia clínica y que el historial la devuelva en orden de registro.
func TestRecordAndListAllergy(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.RecordAllergy(ctx, actor, patients.AllergyInput{
		PatientID: patient.ID,
		Substance: "Penicilina",
		Reaction:  "Erupción cutánea",
		Notes:     "Confirmada por prueba cutánea.",
	})
	if err != nil {
		t.Fatalf("registrar la primera alergia: %v", err)
	}
	if first.ID == 0 || first.CreatedAt.IsZero() {
		t.Errorf("la alergia no quedó sellada por el servidor: %+v", first)
	}
	if first.RegisteredBy != actor {
		t.Errorf("no se registró quién capturó la alergia: %d", first.RegisteredBy)
	}

	if _, err := svc.RecordAllergy(ctx, actor, patients.AllergyInput{
		PatientID: patient.ID,
		Substance: "Mariscos",
		Reaction:  "Urticaria",
	}); err != nil {
		t.Fatalf("registrar la segunda alergia: %v", err)
	}

	history, err := svc.AllergiesForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el historial de alergias: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("se esperaban 2 alergias en el historial, hay %d", len(history))
	}
	if history[0].Substance != "Penicilina" || history[1].Substance != "Mariscos" {
		t.Errorf("el historial no respeta el orden de registro: %+v", history)
	}

	current, err := svc.CurrentAllergies(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer las alergias vigentes: %v", err)
	}
	if len(current) != 2 {
		t.Errorf("se esperaban 2 alergias vigentes, hay %d", len(current))
	}
}

// TestResolveAllergyKeepsHistoryButLeavesCurrent es la prueba central: resolver
// una alergia no la borra; sale del conjunto vigente pero el registro original
// permanece, con el momento y el motivo de la resolución.
func TestResolveAllergyKeepsHistoryButLeavesCurrent(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.RecordAllergy(ctx, actor, patients.AllergyInput{PatientID: patient.ID, Substance: "Penicilina"})
	if err != nil {
		t.Fatalf("registrar la primera alergia: %v", err)
	}
	second, err := svc.RecordAllergy(ctx, actor, patients.AllergyInput{PatientID: patient.ID, Substance: "Mariscos"})
	if err != nil {
		t.Fatalf("registrar la segunda alergia: %v", err)
	}

	if _, err := svc.ResolveAllergy(ctx, actor, first.ID, "Se descartó la alergia."); err != nil {
		t.Fatalf("resolver la alergia: %v", err)
	}

	current, err := svc.CurrentAllergies(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer las alergias vigentes: %v", err)
	}
	if len(current) != 1 || current[0].ID != second.ID {
		t.Fatalf("una alergia resuelta sigue figurando como vigente: %+v", current)
	}

	history, err := svc.AllergiesForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el historial de alergias: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("la resolución debería conservar el registro original: %d filas", len(history))
	}
	var resolved patients.Allergy
	for _, a := range history {
		if a.ID == first.ID {
			resolved = a
		}
	}
	if resolved.ResolvedAt.IsZero() {
		t.Error("no se registró la fecha de resolución")
	}
	if resolved.ResolveReason != "Se descartó la alergia." {
		t.Errorf("no se registró el motivo de la resolución: %q", resolved.ResolveReason)
	}
	if !resolved.Resolved() {
		t.Error("Resolved() debería informar true para una alergia resuelta")
	}

	// Resolver dos veces es un error: la resolución es irreversible y única.
	if _, err := svc.ResolveAllergy(ctx, actor, first.ID, "otra vez"); !errors.Is(err, patients.ErrAlreadyResolved) {
		t.Errorf("err = %v, se esperaba ErrAlreadyResolved al resolver una alergia ya resuelta", err)
	}
}

// TestRecordedAllergyCannotBeModifiedOrDeleted es la prueba negativa obligatoria:
// una alergia registrada es inmutable a nivel de base. El disparador aborta el
// UPDATE y el DELETE, de modo que la única vía para dejar de considerarla vigente
// es resolverla. La fila original permanece intacta.
func TestRecordedAllergyCannotBeModifiedOrDeleted(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	allergy, err := svc.RecordAllergy(ctx, actor, patients.AllergyInput{
		PatientID: patient.ID,
		Substance: "Penicilina",
		Reaction:  "Erupción",
	})
	if err != nil {
		t.Fatalf("registrar la alergia: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE patient_allergies SET substance = 'Ibuprofeno' WHERE id = ?", allergy.ID); err == nil {
		t.Error("se pudo modificar una alergia registrada")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM patient_allergies WHERE id = ?", allergy.ID); err == nil {
		t.Error("se pudo borrar una alergia registrada")
	}

	// La fila sigue ahí, intacta: se comprueba leyendo el dato crudo de la base.
	var substance, reaction string
	if err := db.QueryRowContext(ctx, "SELECT substance, reaction FROM patient_allergies WHERE id = ?", allergy.ID).
		Scan(&substance, &reaction); err != nil {
		t.Fatalf("la alergia registrada desapareció: %v", err)
	}
	if substance != "Penicilina" || reaction != "Erupción" {
		t.Errorf("la alergia cambió: %q / %q", substance, reaction)
	}
}

// TestRecordAllergyRejectsEmptySubstance: la sustancia es el dato esencial de la
// alergia; sin ella el registro no tiene sentido clínico.
func TestRecordAllergyRejectsEmptySubstance(t *testing.T) {
	ctx, _, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)

	if _, err := svc.RecordAllergy(ctx, 0, patients.AllergyInput{PatientID: patient.ID, Substance: "   "}); !errors.Is(err, patients.ErrInvalidAllergy) {
		t.Errorf("err = %v, se esperaba ErrInvalidAllergy para una sustancia vacía", err)
	}
}

// TestRecordAllergyRejectsUnknownPatient: no se registra una alergia a un
// paciente que no existe.
func TestRecordAllergyRejectsUnknownPatient(t *testing.T) {
	ctx, _, svc := newAuthServices(t)

	if _, err := svc.RecordAllergy(ctx, 0, patients.AllergyInput{PatientID: 999999, Substance: "Penicilina"}); !errors.Is(err, patients.ErrPatientNotFound) {
		t.Errorf("err = %v, se esperaba ErrPatientNotFound para un paciente inexistente", err)
	}
}
