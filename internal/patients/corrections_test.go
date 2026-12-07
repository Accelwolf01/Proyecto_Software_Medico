package patients_test

import (
	"errors"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// TestCorrectAdministrativeDataChangesColumnAndRecordsWhy verifica la corrección
// administrativa de una columna: la ficha queda actualizada y la corrección
// guarda quién la pidió, el motivo, quién la aplicó y el antes y el después del
// dato, y aparece en el historial del paciente.
func TestCorrectAdministrativeDataChangesColumnAndRecordsWhy(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	const reason = "El titular pidió corregir su teléfono."
	correction, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      reason,
		Changes:     map[string]string{"phone": "301 000 0000"},
	})
	if err != nil {
		t.Fatalf("corregir el teléfono: %v", err)
	}
	if correction.ID == 0 || correction.CreatedAt.IsZero() {
		t.Errorf("la corrección no quedó sellada por el servidor: %+v", correction)
	}
	if correction.RequestedBy != "titular" || correction.Reason != reason {
		t.Errorf("no se guardó quién pidió la corrección ni el motivo: %+v", correction)
	}
	if correction.CorrectedBy != actor {
		t.Errorf("no se registró quién aplicó la corrección: %d", correction.CorrectedBy)
	}
	if len(correction.Changes) != 1 {
		t.Fatalf("se esperaba un solo cambio, hay %d", len(correction.Changes))
	}
	change := correction.Changes[0]
	if change.FieldKey != "phone" || change.FieldLabel != "Teléfono" {
		t.Errorf("el cambio no quedó identificado: %+v", change)
	}
	if change.Before != patient.Phone || change.After != "301 000 0000" {
		t.Errorf("el antes y el después no quedaron guardados: %+v", change)
	}

	got, err := svc.Get(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el paciente: %v", err)
	}
	if got.Phone != "301 000 0000" {
		t.Errorf("el teléfono de la ficha no se corrigió: %q", got.Phone)
	}

	listed, err := svc.AdministrativeCorrections(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer las correcciones: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != correction.ID {
		t.Fatalf("la corrección no aparece en el historial: %+v", listed)
	}
	if len(listed[0].Changes) != 1 || listed[0].Changes[0].After != "301 000 0000" {
		t.Errorf("el historial no trae el detalle del cambio: %+v", listed[0].Changes)
	}
}

// TestAdministrativeCorrectionsAreNewestFirst triangula el orden del historial:
// la corrección más reciente va primero, para leer el rastro como una línea de
// tiempo de las rectificaciones.
func TestAdministrativeCorrectionsAreNewestFirst(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "Primera corrección.",
		Changes:     map[string]string{"phone": "301 000 0000"},
	})
	if err != nil {
		t.Fatalf("primera corrección: %v", err)
	}
	second, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "Segunda corrección.",
		Changes:     map[string]string{"email": "ana@ejemplo.com"},
	})
	if err != nil {
		t.Fatalf("segunda corrección: %v", err)
	}

	listed, err := svc.AdministrativeCorrections(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer las correcciones: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("se esperaban 2 correcciones, hay %d", len(listed))
	}
	if listed[0].ID != second.ID || listed[1].ID != first.ID {
		t.Errorf("el historial no va de la más reciente a la más antigua: %d, %d", listed[0].ID, listed[1].ID)
	}
}

// TestCorrectAdministrativeDataChangesConfigurableField verifica que una
// corrección pueda dirigirse a un campo configurable del catálogo usando el
// prefijo "field:", y que el rótulo guardado sea el del catálogo.
func TestCorrectAdministrativeDataChangesConfigurableField(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	fieldSvc := fields.NewService(db, audit.NewWriter(db))
	if _, err := fieldSvc.Create(ctx, actor, fields.CreateInput{Key: "eps", Label: "EPS", Type: fields.TypeText}); err != nil {
		t.Fatalf("crear el campo: %v", err)
	}
	if _, err := svc.Update(ctx, actor, patient.ID, patients.Input{
		FullName:    patient.FullName,
		FieldValues: map[string]string{"eps": "Sura"},
	}); err != nil {
		t.Fatalf("cargar el valor del campo: %v", err)
	}

	correction, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "representante",
		Reason:      "Corregir la EPS del titular.",
		Changes:     map[string]string{"field:eps": "Nueva EPS"},
	})
	if err != nil {
		t.Fatalf("corregir el campo configurable: %v", err)
	}
	if len(correction.Changes) != 1 {
		t.Fatalf("se esperaba un solo cambio, hay %d", len(correction.Changes))
	}
	change := correction.Changes[0]
	if change.FieldKey != "eps" || change.FieldLabel != "EPS" {
		t.Errorf("el cambio no quedó identificado con la clave y el rótulo del catálogo: %+v", change)
	}
	if change.Before != "Sura" || change.After != "Nueva EPS" {
		t.Errorf("el antes y el después no quedaron guardados: %+v", change)
	}

	got, err := svc.Get(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el paciente: %v", err)
	}
	if got.FieldValues["eps"] != "Nueva EPS" {
		t.Errorf("el valor del campo no se corrigió: %+v", got.FieldValues)
	}
}

// TestCorrectAdministrativeDataRefusesUnchangedValue es la prueba negativa: si el
// valor pedido es el que ya está, no hay nada que corregir. Se rechaza y no se
// escribe ninguna corrección.
func TestCorrectAdministrativeDataRefusesUnchangedValue(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	_, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "Sin cambios reales.",
		Changes:     map[string]string{"phone": patient.Phone},
	})
	if !errors.Is(err, patients.ErrNoCorrection) {
		t.Fatalf("err = %v, se esperaba ErrNoCorrection para un valor sin cambios", err)
	}

	listed, err := svc.AdministrativeCorrections(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer las correcciones: %v", err)
	}
	if len(listed) != 0 {
		t.Errorf("se escribió una corrección que no cambiaba nada: %+v", listed)
	}
}

// TestCorrectAdministrativeDataRequiresRequesterAndReason exige la prueba de la
// solicitud: sin quién la pidió, sin motivo o sin cambios no se registra nada.
func TestCorrectAdministrativeDataRequiresRequesterAndReason(t *testing.T) {
	ctx, _, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)

	cases := []struct {
		name        string
		requestedBy string
		reason      string
		changes     map[string]string
	}{
		{"sin solicitante", "", "motivo válido", map[string]string{"phone": "301"}},
		{"sin motivo", "titular", "", map[string]string{"phone": "301"}},
		{"sin cambios", "titular", "motivo válido", map[string]string{}},
	}
	for _, tc := range cases {
		_, err := svc.CorrectAdministrativeData(ctx, 0, patient.ID, patients.CorrectionInput{
			RequestedBy: tc.requestedBy,
			Reason:      tc.reason,
			Changes:     tc.changes,
		})
		if !errors.Is(err, patients.ErrInvalidCorrection) {
			t.Errorf("%s: err = %v, se esperaba ErrInvalidCorrection", tc.name, err)
		}
	}
}

// TestCorrectAdministrativeDataRejectsUnknownField: una clave que no corresponde
// a ninguna columna administrativa ni a un campo configurable se rechaza.
func TestCorrectAdministrativeDataRejectsUnknownField(t *testing.T) {
	ctx, _, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)

	_, err := svc.CorrectAdministrativeData(ctx, 0, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "motivo válido",
		Changes:     map[string]string{"documentos": "10203040"},
	})
	if !errors.Is(err, patients.ErrInvalidPatient) {
		t.Errorf("err = %v, se esperaba ErrInvalidPatient para un campo inexistente", err)
	}
}

// TestCorrectAdministrativeDataRejectsUnknownPatient: no se corrige la ficha de
// un paciente que no existe.
func TestCorrectAdministrativeDataRejectsUnknownPatient(t *testing.T) {
	ctx, _, svc := newAuthServices(t)

	_, err := svc.CorrectAdministrativeData(ctx, 0, 999999, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "motivo válido",
		Changes:     map[string]string{"phone": "301"},
	})
	if !errors.Is(err, patients.ErrPatientNotFound) {
		t.Errorf("err = %v, se esperaba ErrPatientNotFound para un paciente inexistente", err)
	}
}

// TestRecordedAdministrativeCorrectionCannotBeModifiedOrDeleted es la prueba
// negativa obligatoria: una corrección registrada es inmutable a nivel de base.
// Los disparadores abortan el UPDATE y el DELETE sobre la corrección y sobre su
// detalle; la fila original permanece intacta.
func TestRecordedAdministrativeCorrectionCannotBeModifiedOrDeleted(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	const reason = "El titular pidió corregir su teléfono."
	correction, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      reason,
		Changes:     map[string]string{"phone": "301 000 0000"},
	})
	if err != nil {
		t.Fatalf("registrar la corrección: %v", err)
	}

	var changeID int64
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM patient_administrative_correction_changes WHERE correction_id = ?", correction.ID).
		Scan(&changeID); err != nil {
		t.Fatalf("leer el detalle de la corrección: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE patient_administrative_corrections SET reason = 'otro' WHERE id = ?", correction.ID); err == nil {
		t.Error("se pudo modificar una corrección registrada")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM patient_administrative_corrections WHERE id = ?", correction.ID); err == nil {
		t.Error("se pudo borrar una corrección registrada")
	}
	if _, err := db.ExecContext(ctx, "UPDATE patient_administrative_correction_changes SET after_value = 'otro' WHERE id = ?", changeID); err == nil {
		t.Error("se pudo modificar el detalle de una corrección registrada")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM patient_administrative_correction_changes WHERE id = ?", changeID); err == nil {
		t.Error("se pudo borrar el detalle de una corrección registrada")
	}

	// La fila sigue ahí, intacta: se comprueba leyendo el dato crudo de la base.
	var storedReason string
	if err := db.QueryRowContext(ctx,
		"SELECT reason FROM patient_administrative_corrections WHERE id = ?", correction.ID).
		Scan(&storedReason); err != nil {
		t.Fatalf("la corrección registrada desapareció: %v", err)
	}
	if storedReason != reason {
		t.Errorf("el motivo de la corrección cambió: %q", storedReason)
	}
}

// TestCorrectAdministrativeDataLeavesClinicalRecordsUntouched es la garantía
// central: corregir datos administrativos toca la ficha y las tablas de
// correcciones, nunca la historia clínica. La atención sembrada queda idéntica.
func TestCorrectAdministrativeDataLeavesClinicalRecordsUntouched(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	res, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, created_by, created_at, updated_at)
		VALUES (?, 'encounter', ?, 'dosis original', ?, ?, ?)`,
		patient.ID, actor, actor, "2026-10-17T00:00:00Z", "2026-10-17T00:00:00Z")
	if err != nil {
		t.Fatalf("no se pudo sembrar la atención: %v", err)
	}
	recordID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id de la atención: %v", err)
	}

	var contentBefore, updatedBefore string
	if err := db.QueryRowContext(ctx,
		"SELECT content, updated_at FROM clinical_records WHERE id = ?", recordID).
		Scan(&contentBefore, &updatedBefore); err != nil {
		t.Fatalf("leer la atención sembrada: %v", err)
	}

	if _, err := svc.CorrectAdministrativeData(ctx, actor, patient.ID, patients.CorrectionInput{
		RequestedBy: "titular",
		Reason:      "El titular pidió corregir su teléfono.",
		Changes:     map[string]string{"phone": "301 000 0000"},
	}); err != nil {
		t.Fatalf("corregir el teléfono: %v", err)
	}

	var contentAfter, updatedAfter string
	if err := db.QueryRowContext(ctx,
		"SELECT content, updated_at FROM clinical_records WHERE id = ?", recordID).
		Scan(&contentAfter, &updatedAfter); err != nil {
		t.Fatalf("leer la atención después de la corrección: %v", err)
	}
	if contentAfter != contentBefore || updatedAfter != updatedBefore {
		t.Errorf("la corrección administrativa tocó la historia clínica: %q/%q -> %q/%q",
			contentBefore, updatedBefore, contentAfter, updatedAfter)
	}
}
