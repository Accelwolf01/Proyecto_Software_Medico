package appointments

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// fixedNow es el reloj de las pruebas: fijo y en UTC, para que los sellos del
// servidor sean verificables.
var fixedNow = time.Date(2026, 10, 19, 8, 0, 0, 0, time.UTC)

// agendaDay es el día sobre el que se agendan las citas de las pruebas.
var agendaDay = time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)

// at devuelve un instante del día de agenda, en UTC.
func at(hour, minute int) time.Time {
	return agendaDay.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func newService(t *testing.T) (context.Context, *sql.DB, *Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "appointments.db"))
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
		username, "Profesional "+username, "hash", fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el usuario %q: %v", username, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del usuario: %v", err)
	}
	// Un profesional ejerce al menos una especialidad: sin eso la agenda no lo
	// ofrece. Los casos que necesitan una cuenta sin especialidades usan
	// seedUserWithoutSpecialty.
	seedSpecialty(t, ctx, db, id, "medicine")
	return id
}

func seedUserWithoutSpecialty(t *testing.T, ctx context.Context, db *sql.DB, username string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		username, "Sin especialidad "+username, "hash", fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el usuario %q: %v", username, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del usuario: %v", err)
	}
	return id
}

func seedSpecialty(t *testing.T, ctx context.Context, db *sql.DB, userID int64, code string) {
	t.Helper()
	if _, err := db.ExecContext(ctx,
		"INSERT OR IGNORE INTO user_specialties (user_id, specialty_code, created_at) VALUES (?, ?, ?)",
		userID, code, fixedNow.Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("asignar la especialidad %q a la cuenta %d: %v", code, userID, err)
	}
}

func seedPatient(t *testing.T, ctx context.Context, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES (?, ?, ?)",
		name, fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el paciente %q: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del paciente: %v", err)
	}
	return id
}

func seedRecord(t *testing.T, ctx context.Context, db *sql.DB, patientID, professionalID int64) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		`INSERT INTO clinical_records (patient_id, kind, professional_id, content, created_by, created_at, updated_at)
		 VALUES (?, 'encounter', ?, 'Atención de prueba', ?, ?, ?)`,
		patientID, professionalID, professionalID,
		fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar la atención: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id de la atención: %v", err)
	}
	return id
}

// openDay habilita la agenda del profesional para todo el día de prueba. Las
// citas solo pueden caer dentro de un bloque abierto; si el bloque ya existe,
// el error de cruce es el resultado esperado.
func openDay(t *testing.T, ctx context.Context, svc *Service, professional int64) {
	t.Helper()
	_, err := svc.CreateAvailability(ctx, professional, AvailabilityInput{
		StartsAt: agendaDay, EndsAt: agendaDay.Add(24 * time.Hour),
	})
	if err != nil && !errors.Is(err, ErrAvailabilityConflict) {
		t.Fatalf("habilitar la agenda de prueba: %v", err)
	}
}

func mustCreate(t *testing.T, ctx context.Context, svc *Service, actor, patient, professional int64, from, to time.Time) Appointment {
	t.Helper()
	openDay(t, ctx, svc, professional)
	appt, err := svc.Create(ctx, actor, CreateInput{
		PatientID: patient, ProfessionalID: professional, StartsAt: from, EndsAt: to,
	})
	if err != nil {
		t.Fatalf("crear la cita: %v", err)
	}
	return appt
}

// TestCreateAppointmentRecordsCreatedEvent verifica que el alta deje la cita y
// su primer evento, con el sello del servidor y el intervalo agendado.
func TestCreateAppointmentRecordsCreatedEvent(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente Uno")

	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if appt.ID == 0 {
		t.Fatal("la cita quedó sin identificador")
	}
	if appt.Status != StatusScheduled {
		t.Errorf("status = %q, se esperaba %q", appt.Status, StatusScheduled)
	}
	if appt.DurationMinutes != 30 {
		t.Errorf("duration_minutes = %d, se esperaban 30", appt.DurationMinutes)
	}
	if appt.CreatedBy != actor {
		t.Errorf("created_by = %d, se esperaba %d", appt.CreatedBy, actor)
	}
	if !appt.CreatedAt.Equal(fixedNow) {
		t.Errorf("created_at = %v, se esperaba el sello del servidor %v", appt.CreatedAt, fixedNow)
	}
	// La cita vuelve con los nombres resueltos, para que la agenda se pueda
	// mostrar sin exigir permisos de padrón ni de usuarios.
	if appt.PatientName != "Paciente Uno" {
		t.Errorf("patient_name = %q, se esperaba el nombre del paciente", appt.PatientName)
	}
	if appt.ProfessionalName != "Profesional ana" {
		t.Errorf("professional_name = %q, se esperaba el nombre del profesional", appt.ProfessionalName)
	}

	events, err := svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("eventos = %d, se esperaba 1", len(events))
	}
	created := events[0]
	if created.Kind != EventCreated {
		t.Errorf("kind = %q, se esperaba %q", created.Kind, EventCreated)
	}
	if created.ActorID != actor {
		t.Errorf("actor_id = %d, se esperaba %d", created.ActorID, actor)
	}
	if created.ActorName != "Profesional ana" {
		t.Errorf("actor_name = %q, se esperaba el nombre del actor", created.ActorName)
	}
	if !created.OccurredAt.Equal(fixedNow) {
		t.Errorf("occurred_at = %v, se esperaba el sello del servidor %v", created.OccurredAt, fixedNow)
	}
	if !created.NewStartsAt.Equal(at(10, 0)) || !created.NewEndsAt.Equal(at(10, 30)) {
		t.Errorf("el evento no guardó el intervalo agendado: %+v", created)
	}
}

// TestCreateAppointmentRejectsProfessionalOverlap: un profesional no puede
// tener dos citas vivas en el mismo horario.
func TestCreateAppointmentRejectsProfessionalOverlap(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patientA := seedPatient(t, ctx, db, "Paciente A")
	patientB := seedPatient(t, ctx, db, "Paciente B")

	mustCreate(t, ctx, svc, actor, patientA, actor, at(10, 0), at(10, 30))

	_, err := svc.Create(ctx, actor, CreateInput{
		PatientID: patientB, ProfessionalID: actor, StartsAt: at(10, 15), EndsAt: at(10, 45),
	})
	if !errors.Is(err, ErrAppointmentConflict) {
		t.Fatalf("error = %v, se esperaba ErrAppointmentConflict", err)
	}
	if !strings.Contains(err.Error(), "profesional") {
		t.Errorf("el error debe explicar que el profesional está ocupado: %v", err)
	}
}

// TestCreateAppointmentRejectsPatientDoubleBooking: un paciente no puede quedar
// agendado dos veces en el mismo horario, aunque cambie el profesional.
func TestCreateAppointmentRejectsPatientDoubleBooking(t *testing.T) {
	ctx, db, svc := newService(t)
	proA := seedUser(t, ctx, db, "ana")
	proB := seedUser(t, ctx, db, "luis")
	patient := seedPatient(t, ctx, db, "Paciente A")

	mustCreate(t, ctx, svc, proA, patient, proA, at(10, 0), at(10, 30))
	openDay(t, ctx, svc, proB)

	_, err := svc.Create(ctx, proB, CreateInput{
		PatientID: patient, ProfessionalID: proB, StartsAt: at(10, 15), EndsAt: at(10, 45),
	})
	if !errors.Is(err, ErrAppointmentConflict) {
		t.Fatalf("error = %v, se esperaba ErrAppointmentConflict", err)
	}
	if !strings.Contains(err.Error(), "paciente") {
		t.Errorf("el error debe explicar que el paciente ya tiene cita: %v", err)
	}
}

// TestAdjacentAppointmentsDoNotConflict es la triangulación del solapamiento:
// una cita que empieza justo cuando termina la anterior es válida. Atrapa una
// comparación con <= en lugar de <.
func TestAdjacentAppointmentsDoNotConflict(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")

	mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))
	if _, err := svc.Create(ctx, actor, CreateInput{
		PatientID: patient, ProfessionalID: actor, StartsAt: at(10, 30), EndsAt: at(11, 0),
	}); err != nil {
		t.Fatalf("dos citas contiguas no deberían chocar: %v", err)
	}
}

// TestCancelKeepsAppointmentAndRecordsWhoWhenWhy: cancelar no borra. La cita
// sigue existiendo, marcada, y el evento dice quién, cuándo y por qué.
func TestCancelKeepsAppointmentAndRecordsWhoWhenWhy(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	cancelled, err := svc.Cancel(ctx, actor, appt.ID, "paciente_no_puede", "")
	if err != nil {
		t.Fatalf("cancelar la cita: %v", err)
	}
	if cancelled.Status != StatusCancelled {
		t.Errorf("status = %q, se esperaba %q", cancelled.Status, StatusCancelled)
	}

	still, err := svc.Get(ctx, appt.ID)
	if err != nil {
		t.Fatalf("la cita cancelada desapareció: %v", err)
	}
	if still.Status != StatusCancelled {
		t.Errorf("la cita guardada no quedó cancelada: %+v", still)
	}

	events, err := svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("eventos = %d, se esperaban 2 (created y cancelled)", len(events))
	}
	cancelEvent := events[1]
	if cancelEvent.Kind != EventCancelled {
		t.Errorf("kind = %q, se esperaba %q", cancelEvent.Kind, EventCancelled)
	}
	if cancelEvent.ActorID != actor {
		t.Errorf("actor_id = %d, se esperaba %d", cancelEvent.ActorID, actor)
	}
	if !cancelEvent.OccurredAt.Equal(fixedNow) {
		t.Errorf("occurred_at = %v, se esperaba el sello del servidor %v", cancelEvent.OccurredAt, fixedNow)
	}
	if cancelEvent.ReasonCode != "paciente_no_puede" {
		t.Errorf("reason_code = %q, se esperaba paciente_no_puede", cancelEvent.ReasonCode)
	}

	if _, err := svc.Cancel(ctx, actor, appt.ID, "paciente_no_puede", ""); !errors.Is(err, ErrNotScheduled) {
		t.Errorf("cancelar dos veces: error = %v, se esperaba ErrNotScheduled", err)
	}
}

// TestCancelRequiresClosedReasonCode: el motivo sale de la lista cerrada y
// "otro" exige texto libre.
func TestCancelRequiresClosedReasonCode(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if _, err := svc.Cancel(ctx, actor, appt.ID, "no_existe", ""); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("motivo desconocido: error = %v, se esperaba ErrInvalidReason", err)
	}
	if _, err := svc.Cancel(ctx, actor, appt.ID, "otro", "   "); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("otro sin texto: error = %v, se esperaba ErrInvalidReason", err)
	}
	if _, err := svc.Cancel(ctx, actor, appt.ID, "otro", "El paciente está de viaje."); err != nil {
		t.Errorf("otro con texto debería aceptarse: %v", err)
	}

	// Un motivo de otro tipo (inasistencia) no sirve para cancelar.
	appt2 := mustCreate(t, ctx, svc, actor, patient, actor, at(11, 0), at(11, 30))
	if _, err := svc.Cancel(ctx, actor, appt2.ID, "no_asistio", ""); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("motivo de inasistencia al cancelar: error = %v, se esperaba ErrInvalidReason", err)
	}
}

// TestCancelAfterArrivalIsRefused: si el paciente ya llegó, ya no es una
// cancelación.
func TestCancelAfterArrivalIsRefused(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if _, err := svc.MarkArrived(ctx, actor, appt.ID); err != nil {
		t.Fatalf("registrar la llegada: %v", err)
	}
	if _, err := svc.Cancel(ctx, actor, appt.ID, "paciente_no_puede", ""); !errors.Is(err, ErrNotScheduled) {
		t.Fatalf("cancelar una cita con llegada: error = %v, se esperaba ErrNotScheduled", err)
	}

	got, err := svc.Get(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer la cita: %v", err)
	}
	if got.Status != StatusArrived {
		t.Errorf("status = %q, se esperaba que siguiera en %q", got.Status, StatusArrived)
	}
}

// TestRescheduleRecordsPreviousAndNewTimes: reprogramar guarda el antes y el
// después en el evento, y respeta los conflictos del horario nuevo.
func TestRescheduleRecordsPreviousAndNewTimes(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	otherPatient := seedPatient(t, ctx, db, "Paciente B")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	moved, err := svc.Reschedule(ctx, actor, appt.ID, RescheduleInput{
		StartsAt: at(11, 0), EndsAt: at(11, 30), ReasonCode: "solicitud_del_paciente",
	})
	if err != nil {
		t.Fatalf("reprogramar la cita: %v", err)
	}
	if !moved.StartsAt.Equal(at(11, 0)) || !moved.EndsAt.Equal(at(11, 30)) {
		t.Errorf("la cita no se movió: %+v", moved)
	}
	if moved.DurationMinutes != 30 {
		t.Errorf("duration_minutes = %d, se esperaban 30", moved.DurationMinutes)
	}
	if moved.Status != StatusScheduled {
		t.Errorf("status = %q, se esperaba %q", moved.Status, StatusScheduled)
	}

	events, err := svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("eventos = %d, se esperaban 2", len(events))
	}
	rescheduled := events[1]
	if rescheduled.Kind != EventRescheduled {
		t.Errorf("kind = %q, se esperaba %q", rescheduled.Kind, EventRescheduled)
	}
	if !rescheduled.PreviousStartsAt.Equal(at(10, 0)) || !rescheduled.PreviousEndsAt.Equal(at(10, 30)) {
		t.Errorf("no se guardó el intervalo anterior: %+v", rescheduled)
	}
	if !rescheduled.NewStartsAt.Equal(at(11, 0)) || !rescheduled.NewEndsAt.Equal(at(11, 30)) {
		t.Errorf("no se guardó el intervalo nuevo: %+v", rescheduled)
	}
	if rescheduled.ReasonCode != "solicitud_del_paciente" {
		t.Errorf("reason_code = %q", rescheduled.ReasonCode)
	}

	// El horario nuevo choca con otra cita del mismo profesional.
	mustCreate(t, ctx, svc, actor, otherPatient, actor, at(12, 0), at(12, 30))
	if _, err := svc.Reschedule(ctx, actor, appt.ID, RescheduleInput{
		StartsAt: at(12, 15), EndsAt: at(12, 45), ReasonCode: "solicitud_del_paciente",
	}); !errors.Is(err, ErrAppointmentConflict) {
		t.Fatalf("reprogramar sobre un horario ocupado: error = %v, se esperaba ErrAppointmentConflict", err)
	}

	// El motivo debe ser del tipo reprogramación.
	if _, err := svc.Reschedule(ctx, actor, appt.ID, RescheduleInput{
		StartsAt: at(13, 0), EndsAt: at(13, 30), ReasonCode: "paciente_no_puede",
	}); !errors.Is(err, ErrInvalidReason) {
		t.Errorf("motivo de cancelación al reprogramar: error = %v, se esperaba ErrInvalidReason", err)
	}
}

// TestNoShowAndArrivalTransitions: inasistencia y llegada solo parten de una
// cita agendada, y cada una deja su evento.
func TestNoShowAndArrivalTransitions(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")

	noShow := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))
	if _, err := svc.MarkNoShow(ctx, actor, noShow.ID, "no_asistio", ""); err != nil {
		t.Fatalf("marcar inasistencia: %v", err)
	}
	got, err := svc.Get(ctx, noShow.ID)
	if err != nil {
		t.Fatalf("leer la cita: %v", err)
	}
	if got.Status != StatusNoShow {
		t.Errorf("status = %q, se esperaba %q", got.Status, StatusNoShow)
	}
	if _, err := svc.MarkArrived(ctx, actor, noShow.ID); !errors.Is(err, ErrNotScheduled) {
		t.Errorf("llegada tras inasistencia: error = %v, se esperaba ErrNotScheduled", err)
	}

	arrived := mustCreate(t, ctx, svc, actor, patient, actor, at(11, 0), at(11, 30))
	if _, err := svc.MarkArrived(ctx, actor, arrived.ID); err != nil {
		t.Fatalf("registrar la llegada: %v", err)
	}
	got, err = svc.Get(ctx, arrived.ID)
	if err != nil {
		t.Fatalf("leer la cita: %v", err)
	}
	if got.Status != StatusArrived {
		t.Errorf("status = %q, se esperaba %q", got.Status, StatusArrived)
	}
	if _, err := svc.MarkArrived(ctx, actor, arrived.ID); !errors.Is(err, ErrNotScheduled) {
		t.Errorf("llegada repetida: error = %v, se esperaba ErrNotScheduled", err)
	}

	events, err := svc.Events(ctx, arrived.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	if len(events) != 2 || events[1].Kind != EventArrived {
		t.Errorf("la llegada no dejó su evento: %+v", events)
	}
}

// TestLinkEncounterCompletesAndRefusesWrongPatient: la llegada se enlaza con la
// atención del mismo paciente y cierra la cita una sola vez.
func TestLinkEncounterCompletesAndRefusesWrongPatient(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	otherPatient := seedPatient(t, ctx, db, "Paciente B")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if _, err := svc.LinkEncounter(ctx, actor, appt.ID, seedRecord(t, ctx, db, patient, actor)); !errors.Is(err, ErrNotScheduled) {
		t.Fatalf("enlazar sin llegada: error = %v, se esperaba ErrNotScheduled", err)
	}
	if _, err := svc.MarkArrived(ctx, actor, appt.ID); err != nil {
		t.Fatalf("registrar la llegada: %v", err)
	}

	foreignRecord := seedRecord(t, ctx, db, otherPatient, actor)
	if _, err := svc.LinkEncounter(ctx, actor, appt.ID, foreignRecord); err == nil {
		t.Fatal("se enlazó una atención de otro paciente")
	}

	ownRecord := seedRecord(t, ctx, db, patient, actor)
	completed, err := svc.LinkEncounter(ctx, actor, appt.ID, ownRecord)
	if err != nil {
		t.Fatalf("enlazar la atención: %v", err)
	}
	if completed.Status != StatusCompleted {
		t.Errorf("status = %q, se esperaba %q", completed.Status, StatusCompleted)
	}
	if completed.LinkedRecordID != ownRecord {
		t.Errorf("linked_record_id = %d, se esperaba %d", completed.LinkedRecordID, ownRecord)
	}

	events, err := svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	last := events[len(events)-1]
	if last.Kind != EventCompleted || last.LinkedRecordID != ownRecord {
		t.Errorf("el cierre no dejó su evento con la atención: %+v", last)
	}

	if _, err := svc.LinkEncounter(ctx, actor, appt.ID, ownRecord); !errors.Is(err, ErrAlreadyLinked) {
		t.Errorf("enlazar dos veces: error = %v, se esperaba ErrAlreadyLinked", err)
	}
}

// TestAppointmentCannotBeDeleted: la base rechaza el DELETE; una cita se
// cancela, nunca se borra.
func TestAppointmentCannotBeDeleted(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if _, err := db.ExecContext(ctx, "DELETE FROM appointments WHERE id = ?", appt.ID); err == nil {
		t.Fatal("la base permitió borrar una cita")
	}
	if _, err := svc.Get(ctx, appt.ID); err != nil {
		t.Fatalf("la cita desapareció: %v", err)
	}
}

// TestAgendaReturnsOverlappingWindow: la agenda devuelve las citas que solapan
// la ventana, incluidas las canceladas, y filtra por profesional.
func TestAgendaReturnsOverlappingWindow(t *testing.T) {
	ctx, db, svc := newService(t)
	proA := seedUser(t, ctx, db, "ana")
	proB := seedUser(t, ctx, db, "luis")
	patientA := seedPatient(t, ctx, db, "Paciente A")
	patientB := seedPatient(t, ctx, db, "Paciente B")
	patientC := seedPatient(t, ctx, db, "Paciente C")
	patientD := seedPatient(t, ctx, db, "Paciente D")

	mustCreate(t, ctx, svc, proA, patientA, proA, at(9, 0), at(9, 30))
	inWindow := mustCreate(t, ctx, svc, proA, patientB, proA, at(10, 0), at(10, 30))
	cancelled := mustCreate(t, ctx, svc, proA, patientC, proA, at(11, 0), at(11, 30))
	mustCreate(t, ctx, svc, proB, patientD, proB, at(10, 0), at(10, 30))

	if _, err := svc.Cancel(ctx, proA, cancelled.ID, "error_de_agenda", ""); err != nil {
		t.Fatalf("cancelar la cita: %v", err)
	}

	window, err := svc.Agenda(ctx, at(9, 45), at(10, 45), 0)
	if err != nil {
		t.Fatalf("consultar la agenda: %v", err)
	}
	if len(window) != 2 {
		t.Fatalf("citas en la ventana = %d, se esperaban 2: %+v", len(window), window)
	}
	if window[0].ID != inWindow.ID && window[1].ID != inWindow.ID {
		t.Errorf("la cita que solapa la ventana no está: %+v", window)
	}

	onlyA, err := svc.Agenda(ctx, at(9, 45), at(10, 45), proA)
	if err != nil {
		t.Fatalf("consultar la agenda del profesional: %v", err)
	}
	if len(onlyA) != 1 || onlyA[0].ID != inWindow.ID {
		t.Errorf("el filtro por profesional no funcionó: %+v", onlyA)
	}

	late, err := svc.Agenda(ctx, at(10, 45), at(12, 0), 0)
	if err != nil {
		t.Fatalf("consultar la agenda de la tarde: %v", err)
	}
	if len(late) != 1 || late[0].ID != cancelled.ID || late[0].Status != StatusCancelled {
		t.Errorf("la cita cancelada debe seguir en la agenda, marcada: %+v", late)
	}

	empty, err := svc.Agenda(ctx, at(14, 0), at(15, 0), 0)
	if err != nil {
		t.Fatalf("consultar una ventana vacía: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("la ventana sin citas devolvió %d", len(empty))
	}
}

// TestReasonsComeFromTheCatalogue comprueba que la lista cerrada se lea de la
// tabla, ordenada, y que "otro" exista en cada tipo.
func TestReasonsComeFromTheCatalogue(t *testing.T) {
	ctx, _, svc := newService(t)

	for _, kind := range []string{"cancel", "no_show", "reschedule"} {
		reasons, err := svc.Reasons(ctx, kind)
		if err != nil {
			t.Fatalf("leer los motivos de %q: %v", kind, err)
		}
		if len(reasons) == 0 {
			t.Fatalf("no hay motivos para %q", kind)
		}
		foundOther := false
		for i, reason := range reasons {
			if reason.Kind != kind {
				t.Errorf("motivo %q con kind %q, se esperaba %q", reason.Code, reason.Kind, kind)
			}
			if i > 0 && reasons[i-1].Position > reason.Position {
				t.Errorf("los motivos de %q no están ordenados por posición", kind)
			}
			if reason.Code == "otro" {
				foundOther = true
			}
		}
		if !foundOther {
			t.Errorf("falta el motivo \"otro\" para %q", kind)
		}
	}
}

// TestCreateRejectsImpossibleIntervals: una cita sin duración o invertida no es
// una cita. La validación ocurre antes de tocar la base.
func TestCreateRejectsImpossibleIntervals(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")

	cases := []struct {
		name   string
		starts time.Time
		ends   time.Time
	}{
		{"invertida", at(11, 0), at(10, 0)},
		{"sin duración", at(10, 0), at(10, 0)},
		{"menos de un minuto", at(10, 0), at(10, 0).Add(30 * time.Second)},
		{"sin inicio", time.Time{}, at(10, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(ctx, actor, CreateInput{
				PatientID: patient, ProfessionalID: actor, StartsAt: tc.starts, EndsAt: tc.ends,
			})
			if !errors.Is(err, ErrInvalidAppointment) {
				t.Fatalf("error = %v, se esperaba ErrInvalidAppointment", err)
			}
		})
	}
}

// TestAppointmentEventsAreAppendOnly: la historia de la cita no se edita ni se
// borra; es la prueba de qué pasó, quién lo hizo y cuándo.
// TestConcurrentCreatesCannotDoubleBook verifica que varias altas simultáneas
// del mismo horario no puedan pasar todas. El chequeo de conflicto y el INSERT
// comparten transacción; si el chequeo se hiciera antes de abrirla, dos altas
// podrían ver el horario libre y reservarlo las dos.
func TestConcurrentCreatesCannotDoubleBook(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patientA := seedPatient(t, ctx, db, "Paciente A")
	patientB := seedPatient(t, ctx, db, "Paciente B")
	openDay(t, ctx, svc, actor)

	const attempts = 4
	results := make(chan error, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			patient := patientA
			if i%2 == 1 {
				patient = patientB
			}
			_, err := svc.Create(ctx, actor, CreateInput{
				PatientID:      patient,
				ProfessionalID: actor,
				StartsAt:       at(10, 0),
				EndsAt:         at(10, 30),
			})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	created := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case errors.Is(err, ErrAppointmentConflict):
		default:
			t.Fatalf("error inesperado en un alta concurrente: %v", err)
		}
	}
	if created != 1 {
		t.Fatalf("se esperaba exactamente un alta exitosa, se obtuvieron %d", created)
	}
}

// TestProfessionalsAreActiveAccounts verifica que la agenda ofrezca solo las
// cuentas activas que ejercen una especialidad: una cuenta deshabilitada o sin
// especialidades no puede recibir citas nuevas.
func TestProfessionalsAreActiveAccounts(t *testing.T) {
	ctx, db, svc := newService(t)
	active := seedUser(t, ctx, db, "ana")
	disabled := seedUser(t, ctx, db, "beto")
	sinEspecialidad := seedUserWithoutSpecialty(t, ctx, db, "carla")
	if _, err := db.ExecContext(ctx,
		"UPDATE users SET disabled_at = ? WHERE id = ?", fixedNow.Format(time.RFC3339Nano), disabled); err != nil {
		t.Fatalf("deshabilitar la cuenta: %v", err)
	}

	items, err := svc.Professionals(ctx, "")
	if err != nil {
		t.Fatalf("listar profesionales: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("profesionales = %d, se esperaba solo la cuenta activa con especialidad: %+v", len(items), items)
	}
	if items[0].ID != active || items[0].FullName != "Profesional ana" {
		t.Errorf("profesional = %+v, se esperaba la cuenta activa", items[0])
	}

	for _, item := range items {
		if item.ID == sinEspecialidad {
			t.Errorf("una cuenta sin especialidades no debe ofrecerse: %+v", item)
		}
	}
}

// TestProfessionalsFilterBySpecialty: el filtro acota a quienes ejercen la
// especialidad pedida, que es lo que usa el alta de citas.
func TestProfessionalsFilterBySpecialty(t *testing.T) {
	ctx, db, svc := newService(t)
	medico := seedUserWithoutSpecialty(t, ctx, db, "ana")
	odontologa := seedUserWithoutSpecialty(t, ctx, db, "beto")
	seedSpecialty(t, ctx, db, medico, "medicine")
	seedSpecialty(t, ctx, db, odontologa, "dentistry")

	items, err := svc.Professionals(ctx, "dentistry")
	if err != nil {
		t.Fatalf("listar profesionales por especialidad: %v", err)
	}
	if len(items) != 1 || items[0].ID != odontologa {
		t.Fatalf("profesionales de odontología = %+v, se esperaba solo beto", items)
	}
	if len(items[0].Specialties) != 1 || items[0].Specialties[0] != "dentistry" {
		t.Errorf("especialidades del profesional = %v, se esperaba [dentistry]", items[0].Specialties)
	}

	medicina, err := svc.Professionals(ctx, "medicine")
	if err != nil {
		t.Fatalf("listar profesionales de medicina: %v", err)
	}
	if len(medicina) != 1 || medicina[0].ID != medico {
		t.Fatalf("profesionales de medicina = %+v, se esperaba solo ana", medicina)
	}
}

func TestAppointmentEventsAreAppendOnly(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	events, err := svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("leer los eventos: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("eventos = %d, se esperaba 1", len(events))
	}

	if _, err := db.ExecContext(ctx, "UPDATE appointment_events SET reason_text = 'reescrito' WHERE appointment_id = ?", appt.ID); err == nil {
		t.Fatal("la base permitió editar un evento de la cita")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM appointment_events WHERE appointment_id = ?", appt.ID); err == nil {
		t.Fatal("la base permitió borrar un evento de la cita")
	}

	events, err = svc.Events(ctx, appt.ID)
	if err != nil {
		t.Fatalf("releer los eventos: %v", err)
	}
	if len(events) != 1 || events[0].ReasonText != "" {
		t.Fatalf("el evento cambió: %+v", events)
	}
}

// TestAvailabilityIsRequiredForBooking: sin bloque abierto no hay cita, y la
// cita debe caber entera en la ventana habilitada.
func TestAvailabilityIsRequiredForBooking(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")

	_, err := svc.Create(ctx, actor, CreateInput{
		PatientID: patient, ProfessionalID: actor, StartsAt: at(10, 0), EndsAt: at(10, 30),
	})
	if !errors.Is(err, ErrNoAvailability) {
		t.Fatalf("error = %v, se esperaba ErrNoAvailability sin agenda habilitada", err)
	}

	if _, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(10, 0), EndsAt: at(12, 0),
	}); err != nil {
		t.Fatalf("habilitar la agenda: %v", err)
	}
	mustCreate(t, ctx, svc, actor, patient, actor, at(10, 30), at(11, 0))

	_, err = svc.Create(ctx, actor, CreateInput{
		PatientID: patient, ProfessionalID: actor, StartsAt: at(11, 45), EndsAt: at(12, 15),
	})
	if !errors.Is(err, ErrNoAvailability) {
		t.Fatalf("error = %v, se esperaba ErrNoAvailability fuera de la ventana", err)
	}
}

// TestCreateAvailabilityRejectsOverlapAndListsOpenBlocks: dos bloques del mismo
// profesional no se cruzan; los contiguos sí, y la lista solo muestra abiertos.
func TestCreateAvailabilityRejectsOverlapAndListsOpenBlocks(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")

	first, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(9, 0), EndsAt: at(11, 0),
	})
	if err != nil {
		t.Fatalf("habilitar la mañana: %v", err)
	}
	if _, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(10, 30), EndsAt: at(12, 0),
	}); !errors.Is(err, ErrAvailabilityConflict) {
		t.Fatalf("error = %v, se esperaba ErrAvailabilityConflict", err)
	}
	if _, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(11, 0), EndsAt: at(13, 0),
	}); err != nil {
		t.Fatalf("habilitar la tarde contigua: %v", err)
	}

	blocks, err := svc.Availability(ctx, at(0, 0), at(23, 59), actor)
	if err != nil {
		t.Fatalf("listar disponibilidad: %v", err)
	}
	if len(blocks) != 2 {
		t.Fatalf("bloques = %d, se esperaban 2", len(blocks))
	}
	if blocks[0].ID != first.ID || blocks[0].ProfessionalName != "Profesional ana" {
		t.Errorf("primer bloque = %+v", blocks[0])
	}
}

// TestCancelAvailabilityRefusesLiveAppointments: un bloque con citas vivas no se
// cierra. Al cancelar la cita, el bloque se cierra y deja de habilitar horarios.
func TestCancelAvailabilityRefusesLiveAppointments(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	block, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(9, 0), EndsAt: at(12, 0),
	})
	if err != nil {
		t.Fatalf("habilitar la agenda: %v", err)
	}
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(10, 0), at(10, 30))

	if _, err := svc.CancelAvailability(ctx, actor, block.ID); !errors.Is(err, ErrAvailabilityInUse) {
		t.Fatalf("error = %v, se esperaba ErrAvailabilityInUse", err)
	}
	if _, err := svc.Cancel(ctx, actor, appt.ID, "paciente_no_puede", ""); err != nil {
		t.Fatalf("cancelar la cita: %v", err)
	}
	closed, err := svc.CancelAvailability(ctx, actor, block.ID)
	if err != nil {
		t.Fatalf("cerrar el bloque: %v", err)
	}
	if closed.CancelledAt.IsZero() || closed.CancelledBy != actor {
		t.Errorf("el bloque no quedó cerrado con su actor: %+v", closed)
	}
	if _, err := svc.Create(ctx, actor, CreateInput{
		PatientID: patient, ProfessionalID: actor, StartsAt: at(10, 0), EndsAt: at(10, 30),
	}); !errors.Is(err, ErrNoAvailability) {
		t.Fatalf("error = %v, se esperaba ErrNoAvailability tras cerrar el bloque", err)
	}
	if _, err := svc.CancelAvailability(ctx, actor, block.ID); !errors.Is(err, ErrAvailabilityClosed) {
		t.Fatalf("error = %v, se esperaba ErrAvailabilityClosed", err)
	}
}

// TestAvailabilityBelongsToItsProfessional: un profesional no cierra el bloque
// de otro, y la ventana del bloque no se edita (se cierra y se abre otra).
func TestAvailabilityBelongsToItsProfessional(t *testing.T) {
	ctx, db, svc := newService(t)
	ana := seedUser(t, ctx, db, "ana")
	luis := seedUser(t, ctx, db, "luis")
	block, err := svc.CreateAvailability(ctx, ana, AvailabilityInput{
		StartsAt: at(9, 0), EndsAt: at(12, 0),
	})
	if err != nil {
		t.Fatalf("habilitar la agenda: %v", err)
	}

	if _, err := svc.CancelAvailability(ctx, luis, block.ID); !errors.Is(err, ErrAvailabilityForbidden) {
		t.Fatalf("error = %v, se esperaba ErrAvailabilityForbidden", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE availability_blocks SET ends_at = ? WHERE id = ?", instant(at(13, 0)), block.ID); err == nil {
		t.Fatal("la base permitió editar la ventana del bloque")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM availability_blocks WHERE id = ?", block.ID); err == nil {
		t.Fatal("la base permitió borrar un bloque de disponibilidad")
	}
}

// TestRescheduleMustStayInsideAvailability: mover una cita fuera de la agenda
// habilitada se rechaza y la cita conserva su horario.
func TestRescheduleMustStayInsideAvailability(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "ana")
	patient := seedPatient(t, ctx, db, "Paciente A")
	if _, err := svc.CreateAvailability(ctx, actor, AvailabilityInput{
		StartsAt: at(9, 0), EndsAt: at(11, 0),
	}); err != nil {
		t.Fatalf("habilitar la agenda: %v", err)
	}
	appt := mustCreate(t, ctx, svc, actor, patient, actor, at(9, 30), at(10, 0))

	if _, err := svc.Reschedule(ctx, actor, appt.ID, RescheduleInput{
		StartsAt: at(11, 30), EndsAt: at(12, 0), ReasonCode: "solicitud_del_paciente",
	}); !errors.Is(err, ErrNoAvailability) {
		t.Fatalf("error = %v, se esperaba ErrNoAvailability", err)
	}
	after, err := svc.Get(ctx, appt.ID)
	if err != nil {
		t.Fatalf("releer la cita: %v", err)
	}
	if !after.StartsAt.Equal(at(9, 30)) {
		t.Errorf("la cita se movió pese al rechazo: %v", after.StartsAt)
	}
}
