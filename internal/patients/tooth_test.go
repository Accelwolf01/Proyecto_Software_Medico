package patients_test

import (
	"errors"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// TestRecordAndListTeeth verifica que los dientes se registren en el odontograma
// y que el listado conserve el orden de registro, cubriendo la notación FDI.
func TestRecordAndListTeeth(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	first, err := svc.RecordTooth(ctx, actor, patients.ToothInput{
		PatientID: patient.ID, Code: "18",
	})
	if err != nil {
		t.Fatalf("registrar el primer diente: %v", err)
	}
	if first.ID == 0 || first.CreatedAt.IsZero() {
		t.Errorf("el diente no quedó sellado por el servidor: %+v", first)
	}
	if first.RecordedBy != actor {
		t.Errorf("no se registró quién capturó el diente: %d", first.RecordedBy)
	}

	for _, code := range []string{"36", "47"} {
		if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: code}); err != nil {
			t.Fatalf("registrar el diente %s: %v", code, err)
		}
	}

	teeth, err := svc.ToothForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el odontograma: %v", err)
	}
	if len(teeth) != 3 || teeth[0].Code != "18" || teeth[1].Code != "36" || teeth[2].Code != "47" {
		t.Errorf("el odontograma no respeta el orden de registro: %+v", teeth)
	}
}

func TestRecordToothRejectsInvalidAndDuplicateCodes(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "9"}); !errors.Is(err, patients.ErrInvalidTooth) {
		t.Errorf("esperaba rechazo por código FDI inválido, obtuvo %v", err)
	}
	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "50"}); !errors.Is(err, patients.ErrInvalidTooth) {
		t.Errorf("esperaba rechazo por cuadrante inválido (5), obtuvo %v", err)
	}

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "18"}); err != nil {
		t.Fatalf("registrar el diente 18: %v", err)
	}
	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "18"}); !errors.Is(err, patients.ErrInvalidTooth) {
		t.Errorf("esperaba rechazo por código duplicado, obtuvo %v", err)
	}
}

func TestResolveToothKeepsRecordButHidesFromCurrent(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	tooth, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "11"})
	if err != nil {
		t.Fatalf("registrar el diente 11: %v", err)
	}

	resolved, err := svc.ResolveTooth(ctx, actor, tooth.ID, "diente extraído")
	if err != nil {
		t.Fatalf("resolver el diente: %v", err)
	}
	if resolved.ResolvedAt.IsZero() || resolved.Reason != "diente extraído" {
		t.Errorf("la resolución no quedó sellada ni con motivo: %+v", resolved)
	}

	all, err := svc.ToothForPatient(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer el odontograma tras resolver: %v", err)
	}
	if len(all) != 1 || all[0].ID != tooth.ID || !all[0].Resolved() {
		t.Errorf("el registro resuelto no debería desaparecer, pero sí quedar: %+v", all)
	}

	current, err := svc.CurrentTeeth(ctx, patient.ID)
	if err != nil {
		t.Fatalf("leer los dientes vigentes: %v", err)
	}
	if len(current) != 0 {
		t.Errorf("un diente resuelto no debe contarse como vigente, pero hay %d", len(current))
	}

	if _, err := svc.ResolveTooth(ctx, actor, tooth.ID, "otra razón"); !errors.Is(err, patients.ErrToothAlreadyResolved) {
		t.Errorf("resolver dos veces un diente no debería ser posible: %v", err)
	}
}

func TestAddSurfaceFinding(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "18"}); err != nil {
		t.Fatalf("registrar el diente 18: %v", err)
	}

	finding, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1,
		Surface:     patients.SurfaceOcclusal,
		Description: "Caries en faceta oclusal",
		Detail:      "OD",
	})
	if err != nil {
		t.Fatalf("registrar el hallazgo: %v", err)
	}
	if finding.ID == 0 || finding.CreatedAt.IsZero() || finding.RecordedBy != actor {
		t.Errorf("el hallazgo no quedó sellado ni con quién lo registró: %+v", finding)
	}

	current, err := svc.CurrentFindingsForTooth(ctx, finding.ToothID)
	if err != nil {
		t.Fatalf("leer los hallazgos vigentes del diente: %v", err)
	}
	if len(current) != 1 || current[0].Surface != patients.SurfaceOcclusal || current[0].Description != "Caries en faceta oclusal" {
		t.Errorf("el hallazgo no quedó vigente con sus datos: %+v", current)
	}
}

func TestAddSurfaceFindingRejectsBadInputAndDuplicates(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "18"}); err != nil {
		t.Fatalf("registrar el diente 18: %v", err)
	}

	if _, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1, Surface: patients.SurfaceMesial, Description: "",
	}); !errors.Is(err, patients.ErrInvalidTooth) {
		t.Errorf("una descripción vacía no debería aceptarse: %v", err)
	}

	if _, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1, Surface: "posterior", Description: "hallazgo inventado",
	}); !errors.Is(err, patients.ErrSurfaceUnknown) {
		t.Errorf("una superficie fuera del catálogo dental no debería aceptarse: %v", err)
	}

	if _, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1, Surface: patients.SurfaceOcclusal, Description: "caries oclusal",
	}); err != nil {
		t.Fatalf("registrar el hallazgo oclusal: %v", err)
	}

	// Una cara de un diente no puede tener dos hallazgos.
	if _, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1, Surface: patients.SurfaceOcclusal, Description: "otra caries",
	}); !errors.Is(err, patients.ErrSurfaceFindingAlreadyExists) {
		t.Errorf("esperaba rechazo por hallazgo duplicado en esa cara, obtuvo %v", err)
	}

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "21"}); err != nil {
		t.Fatalf("registrar el diente 21 para ese caso: %v", err)
	}

	if _, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     2, Surface: patients.SurfaceOcclusal, Description: "caries en otro diente",
	}); err != nil {
		t.Errorf("esa cara pertenece a un diente distinto y sí debería registrarse: %v", err)
	}
}

func TestResolveSurfaceFindingKeepsRecordButHidesFromCurrent(t *testing.T) {
	ctx, db, svc := newAuthServices(t)
	patient := newPatient(t, ctx, svc)
	actor := newActor(t, ctx, db)

	if _, err := svc.RecordTooth(ctx, actor, patients.ToothInput{PatientID: patient.ID, Code: "36"}); err != nil {
		t.Fatalf("registrar el diente 36: %v", err)
	}
	finding, err := svc.AddSurfaceFinding(ctx, actor, patients.SurfaceFindingInput{
		ToothID:     1, Surface: patients.SurfaceMesial, Description: "restauración composite",
	})
	if err != nil {
		t.Fatalf("registrar el hallazgo mesial: %v", err)
	}

	resolved, err := svc.ResolveSurfaceFinding(ctx, actor, finding.ID, "restauración exitosa")
	if err != nil {
		t.Fatalf("resolver el hallazgo: %v", err)
	}
	if resolved.ResolvedAt.IsZero() || resolved.Reason != "restauración exitosa" {
		t.Errorf("la resolución del hallazgo no quedó sellada ni con motivo: %+v", resolved)
	}

	current, err := svc.CurrentFindingsForTooth(ctx, finding.ToothID)
	if err != nil {
		t.Fatalf("leer los hallazgos vigentes tras resolver: %v", err)
	}
	if len(current) != 0 {
		t.Errorf("un hallazgo resuelto no debe contarse como vigente, pero hay %d", len(current))
	}

	if _, err := svc.ResolveSurfaceFinding(ctx, actor, finding.ID, "otra razón"); !errors.Is(err, patients.ErrToothAlreadyResolved) {
		t.Errorf("resolver dos veces un hallazgo no debería ser posible: %v", err)
	}
}
