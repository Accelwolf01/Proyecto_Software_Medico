package patients_test

import (
	"errors"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// TestRecordAndListHistory verifica que un antecedente quede registrado como
// parte de la historia clínica y que el historial lo devuelva en orden de
// registro, cubriendo las cuatro categorías en una sola tabla.
func TestRecordAndListHistory(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryPersonal,
		Description: "Hipertensión arterial",
	})
	if err != nil {
		t.Fatalf("registrar el primer antecedente: %v", err)
	}
	if first.ID == 0 || first.CreatedAt.IsZero() {
		t.Errorf("el antecedente no quedó sellado por el servidor: %+v", first)
	}
	if first.RegisteredBy != actor {
		t.Errorf("no se registró quién capturó el antecedente: %d", first.RegisteredBy)
	}

	if _, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryFamiliar,
		Description: "Diabetes tipo 2 en la madre",
	}); err != nil {
		t.Fatalf("registrar el antecedente familiar: %v", err)
	}
	if _, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistorySurgical,
		Description: "Apendicectomía",
		Detail:      "2015",
	}); err != nil {
		t.Fatalf("registrar el antecedente quirúrgico: %v", err)
	}
	if _, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryMedication,
		Description: "Losartán",
		Detail:      "50 mg cada 12 horas",
	}); err != nil {
		t.Fatalf("registrar la medicación habitual: %v", err)
	}

	history, err := svc.HistoryForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el historial de antecedentes: %v", err)
	}
	if len(history) != 4 {
		t.Fatalf("se esperaban 4 antecedentes en el historial, hay %d", len(history))
	}
	if history[0].Description != "Hipertensión arterial" || history[1].Description != "Diabetes tipo 2 en la madre" ||
		history[2].Description != "Apendicectomía" || history[3].Description != "Losartán" {
		t.Errorf("el historial no respeta el orden de registro: %+v", history)
	}
	if history[3].Detail != "50 mg cada 12 horas" {
		t.Errorf("no se conservó el detalle de la medicación: %q", history[3].Detail)
	}

	current, err := svc.CurrentHistory(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer los antecedentes vigentes: %v", err)
	}
	if len(current) != 4 {
		t.Errorf("se esperaban 4 antecedentes vigentes, hay %d", len(current))
	}
}

// TestResolveHistoryKeepsHistoryButLeavesCurrent es la prueba central: resolver
// un antecedente no lo borra; sale del conjunto vigente pero el registro
// original permanece, con el momento y el motivo de la resolución.
func TestResolveHistoryKeepsHistoryButLeavesCurrent(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistorySurgical,
		Description: "Apendicectomía",
	})
	if err != nil {
		t.Fatalf("registrar el primer antecedente: %v", err)
	}
	second, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryMedication,
		Description: "Losartán",
	})
	if err != nil {
		t.Fatalf("registrar el segundo antecedente: %v", err)
	}

	if _, err := svc.ResolveHistory(ctx, actor, first.ID, "Se aclaró con el paciente."); err != nil {
		t.Fatalf("resolver el antecedente: %v", err)
	}

	current, err := svc.CurrentHistory(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer los antecedentes vigentes: %v", err)
	}
	if len(current) != 1 || current[0].ID != second.ID {
		t.Fatalf("un antecedente resuelto sigue figurando como vigente: %+v", current)
	}

	history, err := svc.HistoryForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el historial de antecedentes: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("la resolución debería conservar el registro original: %d filas", len(history))
	}
	var resolved patients.HistoryEntry
	for _, h := range history {
		if h.ID == first.ID {
			resolved = h
		}
	}
	if resolved.ResolvedAt.IsZero() {
		t.Error("no se registró la fecha de resolución")
	}
	if resolved.ResolveReason != "Se aclaró con el paciente." {
		t.Errorf("no se registró el motivo de la resolución: %q", resolved.ResolveReason)
	}
	if !resolved.Resolved() {
		t.Error("Resolved() debería informar true para un antecedente resuelto")
	}

	// Resolver dos veces es un error: la resolución es irreversible y única.
	if _, err := svc.ResolveHistory(ctx, actor, first.ID, "otra vez"); !errors.Is(err, patients.ErrHistoryAlreadyResolved) {
		t.Errorf("err = %v, se esperaba ErrHistoryAlreadyResolved al resolver un antecedente ya resuelto", err)
	}
}

// TestRecordedHistoryCannotBeModifiedOrDeleted es la prueba negativa obligatoria:
// un antecedente registrado es inmutable a nivel de base. El disparador aborta el
// UPDATE y el DELETE, de modo que la única vía para dejar de considerarlo vigente
// es resolverlo. La fila original permanece intacta.
func TestRecordedHistoryCannotBeModifiedOrDeleted(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	entry, err := svc.RecordHistory(ctx, actor, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryPersonal,
		Description: "Hipertensión arterial",
		Detail:      "diagnosticada en 2018",
	})
	if err != nil {
		t.Fatalf("registrar el antecedente: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE patient_history SET description = 'alterado' WHERE id = ?", entry.ID); err == nil {
		t.Error("se pudo modificar un antecedente registrado")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM patient_history WHERE id = ?", entry.ID); err == nil {
		t.Error("se pudo borrar un antecedente registrado")
	}

	// La fila sigue ahí, intacta: se comprueba leyendo el dato crudo de la base.
	var description, detail string
	if err := db.QueryRowContext(ctx, "SELECT description, detail FROM patient_history WHERE id = ?", entry.ID).
		Scan(&description, &detail); err != nil {
		t.Fatalf("el antecedente registrado desapareció: %v", err)
	}
	if description != "Hipertensión arterial" || detail != "diagnosticada en 2018" {
		t.Errorf("el antecedente cambió: %q / %q", description, detail)
	}
}

// TestRecordHistoryRejectsUnknownCategory: la categoría acota el tipo de
// antecedente; una categoría fuera del conjunto no tiene sentido clínico.
func TestRecordHistoryRejectsUnknownCategory(t *testing.T) {
	ctx, _, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)

	if _, err := svc.RecordHistory(ctx, 0, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    "otro",
		Description: "Antecedente sin categoría",
	}); !errors.Is(err, patients.ErrInvalidHistory) {
		t.Errorf("err = %v, se esperaba ErrInvalidHistory para una categoría desconocida", err)
	}
}

// TestRecordHistoryRejectsEmptyDescription: la descripción es el dato esencial
// del antecedente; sin ella el registro no tiene sentido clínico.
func TestRecordHistoryRejectsEmptyDescription(t *testing.T) {
	ctx, _, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)

	if _, err := svc.RecordHistory(ctx, 0, patients.HistoryInput{
		PatientID:   patient.ID,
		Category:    patients.HistoryPersonal,
		Description: "   ",
	}); !errors.Is(err, patients.ErrInvalidHistory) {
		t.Errorf("err = %v, se esperaba ErrInvalidHistory para una descripción vacía", err)
	}
}

// TestRecordHistoryRejectsUnknownPatient: no se registra un antecedente a un
// paciente que no existe.
func TestRecordHistoryRejectsUnknownPatient(t *testing.T) {
	ctx, _, svc := newAuthServices(t)

	if _, err := svc.RecordHistory(ctx, 0, patients.HistoryInput{
		PatientID:   999999,
		Category:    patients.HistoryPersonal,
		Description: "Hipertensión arterial",
	}); !errors.Is(err, patients.ErrPatientNotFound) {
		t.Errorf("err = %v, se esperaba ErrPatientNotFound para un paciente inexistente", err)
	}
}
