package patients_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// newDeceasedServices abre una base con migraciones y devuelve también la
// conexión, porque la auditoría del fallecimiento se verifica en audit_log.
func newDeceasedServices(t *testing.T) (context.Context, *patients.Service, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "patients.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	auditor := audit.NewWriter(db)
	return ctx, patients.NewService(db, fields.NewService(db, auditor), auditor), db
}

// createUser inserta un usuario para que la clave foránea de
// deceased_recorded_by apunte a alguien real.
func createUser(t *testing.T, ctx context.Context, db *sql.DB, id int64, username string) int64 {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (id, username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		id, username, "Usuario de prueba", "x", now, now); err != nil {
		t.Fatalf("crear el usuario de prueba: %v", err)
	}
	return id
}

func TestMarkDeceasedRecordsWhoAndWhy(t *testing.T) {
	ctx, svc, db := newDeceasedServices(t)
	actor := createUser(t, ctx, db, 7, "medico")

	patient, err := svc.Create(ctx, 0, patients.Input{FullName: "Juana Pérez", DocumentNumber: "10203040"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	if patient.Deceased() {
		t.Fatal("un paciente nuevo no puede estar marcado como fallecido")
	}

	marked, err := svc.MarkDeceased(ctx, actor, patient.ID, patients.DeceasedInput{Date: "2026-03-01", Reason: "Certificado de defunción 1234"})
	if err != nil {
		t.Fatalf("marcar el fallecimiento: %v", err)
	}
	if !marked.Deceased() || marked.DeceasedAt != "2026-03-01" {
		t.Errorf("fallecimiento mal guardado: %+v", marked)
	}
	if marked.DeceasedReason != "Certificado de defunción 1234" || marked.DeceasedRecordedBy != actor {
		t.Errorf("constancia incompleta: %+v", marked)
	}
	if marked.DeceasedRecordedAt.IsZero() {
		t.Error("no quedó registrado cuándo se marcó el fallecimiento")
	}

	got, err := svc.Get(ctx, patient.ID)
	if err != nil {
		t.Fatalf("releer el paciente: %v", err)
	}
	if !got.Deceased() || got.DeceasedAt != marked.DeceasedAt {
		t.Errorf("el fallecimiento no se conservó al releer: %+v", got)
	}

	var action, entityType, entityID string
	if err := db.QueryRowContext(ctx,
		"SELECT action, entity_type, entity_id FROM audit_log ORDER BY id DESC LIMIT 1").
		Scan(&action, &entityType, &entityID); err != nil {
		t.Fatalf("leer la auditoría: %v", err)
	}
	if action != "patient.deceased" || entityType != "patient" {
		t.Errorf("auditoría inesperada: %s %s %s", action, entityType, entityID)
	}
}

func TestMarkDeceasedIsOnceOnly(t *testing.T) {
	ctx, svc, db := newDeceasedServices(t)
	actor := createUser(t, ctx, db, 1, "medico")

	patient, err := svc.Create(ctx, 0, patients.Input{FullName: "Juana Pérez"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	if _, err := svc.MarkDeceased(ctx, actor, patient.ID, patients.DeceasedInput{Date: "2026-03-01", Reason: "Certificado"}); err != nil {
		t.Fatalf("primer fallecimiento: %v", err)
	}
	if _, err := svc.MarkDeceased(ctx, actor, patient.ID, patients.DeceasedInput{Date: "2026-03-02", Reason: "Otro"}); !errors.Is(err, patients.ErrAlreadyDeceased) {
		t.Fatalf("se esperaba ErrAlreadyDeceased, hubo %v", err)
	}
}

func TestMarkDeceasedValidatesDateAndReason(t *testing.T) {
	ctx, svc, db := newDeceasedServices(t)
	actor := createUser(t, ctx, db, 1, "medico")

	patient, err := svc.Create(ctx, 0, patients.Input{FullName: "Juana Pérez"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	cases := []struct {
		name string
		in   patients.DeceasedInput
	}{
		{"sin motivo", patients.DeceasedInput{Date: "2026-03-01"}},
		{"fecha vacía", patients.DeceasedInput{Reason: "Certificado"}},
		{"fecha mal formada", patients.DeceasedInput{Date: "01/03/2026", Reason: "Certificado"}},
		{"fecha futura", patients.DeceasedInput{Date: time.Now().AddDate(1, 0, 0).Format("2006-01-02"), Reason: "Certificado"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.MarkDeceased(ctx, actor, patient.ID, tc.in); !errors.Is(err, patients.ErrInvalidPatient) {
				t.Fatalf("se esperaba ErrInvalidPatient, hubo %v", err)
			}
		})
	}
	if got, err := svc.Get(ctx, patient.ID); err != nil {
		t.Fatalf("releer el paciente: %v", err)
	} else if got.Deceased() {
		t.Fatal("un intento rechazado no puede marcar el fallecimiento")
	}
}

func TestUpdateKeepsDeceasedData(t *testing.T) {
	ctx, svc, db := newDeceasedServices(t)
	actor := createUser(t, ctx, db, 3, "medico")

	patient, err := svc.Create(ctx, 0, patients.Input{FullName: "Juana Pérez", DocumentNumber: "10203040"})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	marked, err := svc.MarkDeceased(ctx, actor, patient.ID, patients.DeceasedInput{Date: "2026-03-01", Reason: "Certificado"})
	if err != nil {
		t.Fatalf("marcar el fallecimiento: %v", err)
	}

	updated, err := svc.Update(ctx, 3, patient.ID, patients.Input{
		FullName: "Juana Pérez de Ríos", DocumentType: "CC", DocumentNumber: "10203040", Phone: "300 555 0000",
	})
	if err != nil {
		t.Fatalf("editar el paciente: %v", err)
	}
	if updated.FullName != "Juana Pérez de Ríos" {
		t.Errorf("la edición no se aplicó: %+v", updated)
	}
	if !updated.Deceased() || updated.DeceasedAt != marked.DeceasedAt || updated.DeceasedRecordedBy != actor {
		t.Errorf("la edición perdió el fallecimiento: %+v", updated)
	}
}
