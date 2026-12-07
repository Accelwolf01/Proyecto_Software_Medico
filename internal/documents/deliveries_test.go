package documents

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// newDeliveries arma el servicio de entregas sobre una base recién migrada.
func newDeliveries(t *testing.T) (context.Context, *sql.DB, *Service, *DeliveryService) {
	t.Helper()
	ctx, db, svc := newService(t)
	ds := NewDeliveryService(db, svc.auditor)
	ds.now = func() time.Time { return fixedNow }
	return ctx, db, svc, ds
}

func TestRecordPrivacyNoticeDeliveryFreezesCurrentVersion(t *testing.T) {
	ctx, db, svc, ds := newDeliveries(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Ana Ríos", "CC", "10203040")

	v1, err := svc.PublishVersion(ctx, actor, PrivacyNoticeTypeCode, VersionInput{
		Title: "Aviso de privacidad",
		Body:  "Texto de la versión uno.",
	})
	if err != nil {
		t.Fatalf("publicar la v1: %v", err)
	}
	first, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientDocument:     "10203040",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumPaper,
	})
	if err != nil {
		t.Fatalf("registrar la primera entrega: %v", err)
	}
	if first.TemplateVersionID != v1.ID || first.TemplateVersion != 1 {
		t.Fatalf("la entrega no quedó atada a la v1: %+v", first)
	}
	if first.Body != "Texto de la versión uno." || first.BodyHash != bodyHash("Texto de la versión uno.") {
		t.Fatalf("la entrega no congeló el cuerpo de la v1: %+v", first)
	}
	if !first.DeliveredAt.Equal(fixedNow) {
		t.Fatalf("el momento debe ser el del servidor: %v", first.DeliveredAt)
	}

	if _, err := svc.PublishVersion(ctx, actor, PrivacyNoticeTypeCode, VersionInput{
		Title: "Aviso de privacidad",
		Body:  "Texto de la versión dos.",
	}); err != nil {
		t.Fatalf("publicar la v2: %v", err)
	}
	second, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumOnScreen,
	})
	if err != nil {
		t.Fatalf("registrar la segunda entrega: %v", err)
	}
	if second.TemplateVersion != 2 || second.Body != "Texto de la versión dos." {
		t.Fatalf("la segunda entrega debe usar la v2: %+v", second)
	}

	items, err := ds.PrivacyNoticeDeliveries(ctx, patient)
	if err != nil {
		t.Fatalf("listar las entregas: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("se esperaban 2 entregas, hay %d", len(items))
	}
	if items[0].Body != "Texto de la versión uno." {
		t.Fatalf("la primera entrega debe conservar la v1: %q", items[0].Body)
	}
}

func TestRecordPrivacyNoticeDeliveryRequiresPublishedVersion(t *testing.T) {
	ctx, db, _, ds := newDeliveries(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Ana Ríos", "CC", "10203040")

	_, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumPaper,
	})
	if !errors.Is(err, ErrPrivacyNoticeNotPublished) {
		t.Fatalf("se esperaba ErrPrivacyNoticeNotPublished, fue %v", err)
	}
}

func TestRecordPrivacyNoticeDeliveryValidatesInput(t *testing.T) {
	ctx, db, svc, ds := newDeliveries(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Ana Ríos", "CC", "10203040")
	if _, err := svc.PublishVersion(ctx, actor, PrivacyNoticeTypeCode, VersionInput{
		Title: "Aviso de privacidad",
		Body:  "Texto.",
	}); err != nil {
		t.Fatalf("publicar la versión: %v", err)
	}

	valid := PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumPaper,
	}

	cases := []struct {
		name string
		edit func(*PrivacyNoticeDeliveryInput)
	}{
		{"sin nombre", func(in *PrivacyNoticeDeliveryInput) { in.RecipientName = "  " }},
		{"calidad desconocida", func(in *PrivacyNoticeDeliveryInput) { in.RecipientRelationship = "vecino" }},
		{"medio desconocido", func(in *PrivacyNoticeDeliveryInput) { in.Medium = "fax" }},
		{"sin paciente", func(in *PrivacyNoticeDeliveryInput) { in.PatientID = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := valid
			tc.edit(&in)
			if _, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, in); !errors.Is(err, ErrInvalidDelivery) {
				t.Fatalf("se esperaba ErrInvalidDelivery, fue %v", err)
			}
		})
	}

	in := valid
	in.PatientID = 9999
	if _, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, in); !errors.Is(err, ErrPatientNotFound) {
		t.Fatalf("se esperaba ErrPatientNotFound, fue %v", err)
	}
}

func TestPrivacyNoticeDeliveryIsImmutable(t *testing.T) {
	ctx, db, svc, ds := newDeliveries(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Ana Ríos", "CC", "10203040")
	if _, err := svc.PublishVersion(ctx, actor, PrivacyNoticeTypeCode, VersionInput{
		Title: "Aviso de privacidad",
		Body:  "Texto.",
	}); err != nil {
		t.Fatalf("publicar la versión: %v", err)
	}
	delivery, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumPaper,
	})
	if err != nil {
		t.Fatalf("registrar la entrega: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE privacy_notice_deliveries SET notes = 'otra cosa' WHERE id = ?", delivery.ID); err == nil {
		t.Fatal("la base permitió modificar una constancia de entrega")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM privacy_notice_deliveries WHERE id = ?", delivery.ID); err == nil {
		t.Fatal("la base permitió borrar una constancia de entrega")
	}
}

func TestRecordPrivacyNoticeDeliveryAudits(t *testing.T) {
	ctx, db, svc, ds := newDeliveries(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Ana Ríos", "CC", "10203040")
	if _, err := svc.PublishVersion(ctx, actor, PrivacyNoticeTypeCode, VersionInput{
		Title: "Aviso de privacidad",
		Body:  "Texto.",
	}); err != nil {
		t.Fatalf("publicar la versión: %v", err)
	}
	if _, err := ds.RecordPrivacyNoticeDelivery(ctx, actor, PrivacyNoticeDeliveryInput{
		PatientID:             patient,
		RecipientName:         "Ana Ríos",
		RecipientRelationship: DeliveryRecipientTitular,
		Medium:                DeliveryMediumPaper,
	}); err != nil {
		t.Fatalf("registrar la entrega: %v", err)
	}

	var count int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM audit_log WHERE action = ?", "patient.privacy_notice.deliver").Scan(&count); err != nil {
		t.Fatalf("consultar la auditoría: %v", err)
	}
	if count != 1 {
		t.Fatalf("se esperaba un evento de auditoría, hay %d", count)
	}
}
