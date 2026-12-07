// Package appointments administra la agenda de citas.
//
// La agenda es aditiva: una cita nunca se elimina. Cancelar, reprogramar,
// registrar la llegada, la inasistencia o el cierre son eventos que se agregan
// al historial de la cita con su actor, su motivo y la marca de tiempo del
// servidor. La cita cancelada sigue existiendo y se sigue viendo en la agenda,
// marcada: si el paciente reclama, el consultorio puede responderle por qué.
//
// La columna status es una caché del último evento, actualizada en la misma
// transacción que lo agrega. Sirve para responder la agenda sin recorrer todo el
// historial; la fuente de verdad es la tabla de eventos.
//
// El servidor es ajeno a la zona horaria del consultorio. Los instantes se
// guardan en UTC y las consultas de agenda reciben un desde y un hasta
// explícitos: la interfaz calcula los límites del día local y los envía. Este
// paquete nunca adivina qué es "hoy" para el consultorio.
//
// Las horas de una cita las provee quien agenda (una persona fija "martes a las
// 10:00"), así que starts_at y ends_at se aceptan del llamador y se validan. En
// cambio, el momento de cada evento y las marcas de creación y edición los sella
// el servidor: nunca se acepta un "ahora" provisto por el cliente.
package appointments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Errores de la agenda.
var (
	// ErrAppointmentNotFound indica que no existe la cita indicada.
	ErrAppointmentNotFound = errors.New("la cita no existe")
	// ErrInvalidAppointment indica datos de cita inválidos.
	ErrInvalidAppointment = errors.New("datos de cita inválidos")
	// ErrAppointmentConflict indica que el horario pedido se cruza con otra cita
	// viva. El mensaje aclara si el choque es del profesional o del paciente.
	ErrAppointmentConflict = errors.New("el horario se cruza con otra cita")
	// ErrInvalidReason indica que el motivo no pertenece a la lista cerrada del
	// tipo de evento, que está inactivo, o que "otro" llegó sin texto libre.
	ErrInvalidReason = errors.New("motivo de la cita inválido")
	// ErrNotScheduled indica que la cita ya no está agendada. Solo una cita en
	// estado agendado admite reprogramación, cancelación, llegada o inasistencia.
	ErrNotScheduled = errors.New("la cita no está agendada: solo una cita agendada admite este cambio")
	// ErrAlreadyLinked indica que la cita ya está enlazada con una atención.
	ErrAlreadyLinked = errors.New("la cita ya está enlazada con una atención")
	// ErrAvailabilityNotFound indica que no existe el bloque de disponibilidad.
	ErrAvailabilityNotFound = errors.New("el bloque de disponibilidad no existe")
	// ErrInvalidAvailability indica una ventana de disponibilidad inválida.
	ErrInvalidAvailability = errors.New("datos de disponibilidad inválidos")
	// ErrAvailabilityConflict indica que el bloque se cruza con otro bloque
	// abierto del mismo profesional.
	ErrAvailabilityConflict = errors.New("el bloque se cruza con otra disponibilidad abierta")
	// ErrNoAvailability indica que la cita cae fuera de la agenda habilitada del
	// profesional. Sin bloque abierto que cubra el intervalo no hay cita.
	ErrNoAvailability = errors.New("el profesional no habilitó agenda en ese horario")
	// ErrAvailabilityInUse indica que el bloque todavía tiene citas vivas y no
	// se puede cerrar sin reprogramarlas o cancelarlas primero.
	ErrAvailabilityInUse = errors.New("el bloque tiene citas agendadas")
	// ErrAvailabilityForbidden indica que el bloque pertenece a otro profesional.
	ErrAvailabilityForbidden = errors.New("el bloque pertenece a otro profesional")
	// ErrAvailabilityClosed indica que el bloque ya estaba cerrado.
	ErrAvailabilityClosed = errors.New("el bloque de disponibilidad ya está cerrado")
)

// Status es el estado de una cita. Es la caché del último evento de su
// historial, no la fuente de verdad.
type Status string

const (
	// StatusScheduled es una cita agendada, todavía no atendida.
	StatusScheduled Status = "scheduled"
	// StatusArrived es una cita cuyo paciente ya llegó y espera atención.
	StatusArrived Status = "arrived"
	// StatusCancelled es una cita cancelada con su evento y su motivo.
	StatusCancelled Status = "cancelled"
	// StatusNoShow es una cita en la que el paciente no asistió.
	StatusNoShow Status = "no_show"
	// StatusCompleted es una cita cerrada contra la atención que produjo.
	StatusCompleted Status = "completed"
)

// EventKind distingue los eventos que componen la historia de una cita.
type EventKind string

const (
	// EventCreated es el alta de la cita.
	EventCreated EventKind = "created"
	// EventRescheduled es un cambio de horario, con el antes y el después.
	EventRescheduled EventKind = "rescheduled"
	// EventCancelled es la cancelación de la cita.
	EventCancelled EventKind = "cancelled"
	// EventNoShow es la inasistencia del paciente.
	EventNoShow EventKind = "no_show"
	// EventArrived es la llegada del paciente.
	EventArrived EventKind = "arrived"
	// EventCompleted es el cierre de la cita contra su atención.
	EventCompleted EventKind = "completed"
)

// Appointment es una cita de la agenda.
type Appointment struct {
	ID             int64
	PatientID      int64
	ProfessionalID int64
	// PatientName y ProfessionalName se resuelven al leer la cita, para que la
	// agenda se pueda mostrar sin exigir permiso de padrón ni de usuarios. Son de
	// solo lectura: se ignoran al crear.
	PatientName      string
	ProfessionalName string
	StartsAt         time.Time
	EndsAt           time.Time
	DurationMinutes  int
	// Status es la caché del último evento. La historia vive en appointment_events.
	Status Status
	Notes  string
	// SpecialtyCode es un código libre, sin clave foránea: desactivar una
	// especialidad no rompe la historia de la agenda.
	SpecialtyCode string
	// LinkedRecordID es la atención que produjo la llegada; cero hasta el cierre.
	LinkedRecordID int64
	CreatedBy      int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Event es un evento de la historia de una cita.
type Event struct {
	ID            int64
	AppointmentID int64
	Kind          EventKind
	ActorID       int64
	// ActorName resuelve quién hizo el cambio, para que la historia de la cita
	// se pueda leer sin exigir el permiso de administración de usuarios.
	ActorName  string
	OccurredAt time.Time
	ReasonCode string
	ReasonText string
	// PreviousStartsAt y PreviousEndsAt solo tienen valor en una reprogramación.
	PreviousStartsAt time.Time
	NewStartsAt      time.Time
	PreviousEndsAt   time.Time
	NewEndsAt        time.Time
	LinkedRecordID   int64
}

// Professional es una cuenta activa que puede recibir citas. La agenda solo
// necesita el nombre para ofrecer el filtro y el alta, sin exigir el permiso de
// administración de usuarios.
type Professional struct {
	ID       int64
	FullName string
	// Specialties son las especialidades que ejerce. La agenda las usa para
	// ofrecer solo a quien atiende la especialidad elegida.
	Specialties []string
}

// Availability es una ventana concreta en la que el profesional atiende. Las
// citas solo pueden ocupar intervalos cubiertos por un bloque abierto.
type Availability struct {
	ID               int64
	ProfessionalID   int64
	ProfessionalName string
	StartsAt         time.Time
	EndsAt           time.Time
	Notes            string
	CreatedBy        int64
	CreatedAt        time.Time
	CancelledBy      int64
	CancelledAt      time.Time
}

// AvailabilityInput reúne la ventana que el profesional habilita. Las marcas de
// creación las pone el servidor; el profesional solo provee el intervalo.
type AvailabilityInput struct {
	StartsAt time.Time
	EndsAt   time.Time
	Notes    string
}

// Reason es un motivo de la lista cerrada, guardado en datos para que el dueño
// del consultorio pueda contarlo y reportarlo.
type Reason struct {
	Code     string
	Label    string
	Kind     string
	Position int
}

// CreateInput reúne los datos de alta de una cita. Las horas las provee quien
// agenda; las marcas de tiempo del evento las pone el servidor.
type CreateInput struct {
	PatientID      int64
	ProfessionalID int64
	StartsAt       time.Time
	EndsAt         time.Time
	Notes          string
	SpecialtyCode  string
}

// RescheduleInput reúne el horario nuevo y su motivo.
type RescheduleInput struct {
	StartsAt   time.Time
	EndsAt     time.Time
	ReasonCode string
	ReasonText string
}

// Service administra la agenda.
type Service struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewService construye el servicio sobre la base dada. El auditor puede ser nil
// en pruebas de esquema, en cuyo caso no se registran eventos de auditoría.
func NewService(db *sql.DB, auditor permissions.Auditor) *Service {
	return &Service{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

const appointmentColumns = `a.id, a.patient_id, a.professional_id, a.starts_at, a.ends_at,
	a.duration_minutes, a.status, a.notes, a.specialty_code, a.linked_record_id,
	a.created_by, a.created_at, a.updated_at, p.full_name, u.full_name`

// appointmentFrom une el paciente y el profesional para que la agenda muestre
// nombres, no identificadores. No filtra: las claves foráneas garantizan ambas
// filas, y una cita sin nombre visible no debe desaparecer de la agenda.
const appointmentFrom = ` FROM appointments a
	JOIN patients p ON p.id = a.patient_id
	JOIN users u ON u.id = a.professional_id`

const eventColumns = `e.id, e.appointment_id, e.kind, e.actor_id, e.occurred_at, e.reason_code,
	e.reason_text, e.previous_starts_at, e.new_starts_at, e.previous_ends_at, e.new_ends_at,
	e.linked_record_id, u.full_name`

// Create registra una cita, su evento de alta y la auditoría en una sola
// transacción. Rechaza un intervalo vacío o invertido y un horario ocupado.
// No rechaza agendar en el pasado: reconstruir la agenda es un caso legítimo.
func (s *Service) Create(ctx context.Context, actorID int64, in CreateInput) (Appointment, error) {
	starts, ends, minutes, err := normalizeInterval(in.StartsAt, in.EndsAt)
	if err != nil {
		return Appointment{}, err
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return Appointment{}, err
	}
	if err := s.requireProfessional(ctx, in.ProfessionalID); err != nil {
		return Appointment{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Appointment{}, fmt.Errorf("iniciar la transacción del alta de la cita: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// La disponibilidad y el conflicto se verifican dentro de la transacción: si
	// se hicieran antes de abrirla, otra alta podría ocupar ese horario entre el
	// SELECT y el INSERT. Con una sola conexión, abrir la transacción serializa
	// ambos pasos.
	if err := s.checkAvailability(ctx, tx, in.ProfessionalID, starts, ends); err != nil {
		return Appointment{}, err
	}
	if err := s.checkConflict(ctx, tx, in.PatientID, in.ProfessionalID, starts, ends, 0); err != nil {
		return Appointment{}, err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO appointments (patient_id, professional_id, starts_at, ends_at, duration_minutes, status,
			notes, specialty_code, created_by, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 'scheduled', ?, ?, ?, ?, ?)`,
		in.PatientID, in.ProfessionalID, instant(starts), instant(ends), minutes,
		strings.TrimSpace(in.Notes), strings.TrimSpace(in.SpecialtyCode), actorID, stamp(now), stamp(now))
	if err != nil {
		return Appointment{}, fmt.Errorf("registrar la cita: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Appointment{}, fmt.Errorf("obtener el id de la cita: %w", err)
	}

	appt := Appointment{
		ID: id, PatientID: in.PatientID, ProfessionalID: in.ProfessionalID,
		StartsAt: starts, EndsAt: ends, DurationMinutes: minutes, Status: StatusScheduled,
		Notes: strings.TrimSpace(in.Notes), SpecialtyCode: strings.TrimSpace(in.SpecialtyCode),
		CreatedBy: actorID, CreatedAt: now, UpdatedAt: now,
	}
	event, err := s.appendEvent(ctx, tx, appt, Event{
		Kind: EventCreated, NewStartsAt: starts, NewEndsAt: ends,
	}, actorID, now)
	if err != nil {
		return Appointment{}, err
	}
	if err := s.audit(ctx, tx, actorID, "appointment.create", id, "", appointmentEventState(appt, event)); err != nil {
		return Appointment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Appointment{}, fmt.Errorf("confirmar el alta de la cita: %w", err)
	}
	// Se relee para devolver la cita con los nombres resueltos, igual que la
	// agenda: el alta y la consulta no deben describir la misma cita distinto.
	return s.Get(ctx, id)
}

// Get devuelve una cita por su identificador.
func (s *Service) Get(ctx context.Context, id int64) (Appointment, error) {
	var (
		appt      Appointment
		status    string
		starts    string
		ends      string
		linked    sql.NullInt64
		createdAt string
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT "+appointmentColumns+appointmentFrom+" WHERE a.id = ?", id).
		Scan(&appt.ID, &appt.PatientID, &appt.ProfessionalID, &starts, &ends, &appt.DurationMinutes, &status,
			&appt.Notes, &appt.SpecialtyCode, &linked, &appt.CreatedBy, &createdAt, &updatedAt,
			&appt.PatientName, &appt.ProfessionalName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Appointment{}, ErrAppointmentNotFound
		}
		return Appointment{}, fmt.Errorf("consultar la cita: %w", err)
	}
	appt.Status = Status(status)
	appt.StartsAt = parseTime(starts)
	appt.EndsAt = parseTime(ends)
	if linked.Valid {
		appt.LinkedRecordID = linked.Int64
	}
	appt.CreatedAt = parseTime(createdAt)
	appt.UpdatedAt = parseTime(updatedAt)
	return appt, nil
}

// Events devuelve la historia de la cita, del evento más antiguo al más nuevo.
func (s *Service) Events(ctx context.Context, id int64) ([]Event, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+eventColumns+` FROM appointment_events e
		 JOIN users u ON u.id = e.actor_id
		 WHERE e.appointment_id = ? ORDER BY e.occurred_at, e.id`, id)
	if err != nil {
		return nil, fmt.Errorf("consultar los eventos de la cita: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Event
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

// Agenda devuelve las citas que solapan la ventana [from, to), ordenadas por
// inicio. professionalID igual a cero incluye a todos los profesionales. Las
// citas canceladas se devuelven igual: la interfaz las muestra atenuadas,
// porque una cita cancelada nunca desaparece de la agenda.
func (s *Service) Agenda(ctx context.Context, from, to time.Time, professionalID int64) ([]Appointment, error) {
	if from.IsZero() || to.IsZero() {
		return nil, fmt.Errorf("%w: la ventana de la agenda necesita un desde y un hasta", ErrInvalidAppointment)
	}
	if !to.After(from) {
		return nil, fmt.Errorf("%w: el hasta de la agenda debe ser posterior al desde", ErrInvalidAppointment)
	}

	query := "SELECT " + appointmentColumns + appointmentFrom + `
		WHERE a.starts_at < ? AND a.ends_at > ?`
	args := []any{instant(to), instant(from)}
	if professionalID > 0 {
		query += " AND a.professional_id = ?"
		args = append(args, professionalID)
	}
	query += " ORDER BY a.starts_at, a.id"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar la agenda: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Appointment
	for rows.Next() {
		appt, err := scanAppointment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, appt)
	}
	return out, rows.Err()
}

// Reschedule mueve una cita agendada a un horario nuevo, con su motivo. Guarda
// el intervalo anterior y el nuevo en el evento, y verifica los conflictos del
// horario nuevo excluyendo a la propia cita.
func (s *Service) Reschedule(ctx context.Context, actorID, id int64, in RescheduleInput) (Appointment, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Appointment{}, err
	}
	if current.Status != StatusScheduled {
		return Appointment{}, ErrNotScheduled
	}
	starts, ends, minutes, err := normalizeInterval(in.StartsAt, in.EndsAt)
	if err != nil {
		return Appointment{}, err
	}
	reasonCode, reasonText, err := s.requireReason(ctx, "reschedule", in.ReasonCode, in.ReasonText)
	if err != nil {
		return Appointment{}, err
	}
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Appointment{}, fmt.Errorf("iniciar la transacción de la reprogramación: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// La disponibilidad y el conflicto van dentro de la transacción, igual que
	// en el alta: el horario nuevo no puede quedar fuera de la agenda habilitada
	// ni ocupado entre la verificación y el UPDATE.
	if err := s.checkAvailability(ctx, tx, current.ProfessionalID, starts, ends); err != nil {
		return Appointment{}, err
	}
	if err := s.checkConflict(ctx, tx, current.PatientID, current.ProfessionalID, starts, ends, id); err != nil {
		return Appointment{}, err
	}

	// El WHERE repite la condición de estado: si la cita cambió entre la lectura
	// y la escritura, la fila no se toca y se informa el mismo error de dominio.
	res, err := tx.ExecContext(ctx,
		`UPDATE appointments SET starts_at = ?, ends_at = ?, duration_minutes = ?, updated_at = ?
		 WHERE id = ? AND status = 'scheduled'`,
		instant(starts), instant(ends), minutes, stamp(now), id)
	if err != nil {
		return Appointment{}, fmt.Errorf("reprogramar la cita: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Appointment{}, fmt.Errorf("verificar la reprogramación: %w", err)
	}
	if affected == 0 {
		return Appointment{}, ErrNotScheduled
	}

	moved := current
	moved.StartsAt = starts
	moved.EndsAt = ends
	moved.DurationMinutes = minutes
	moved.UpdatedAt = now

	event, err := s.appendEvent(ctx, tx, moved, Event{
		Kind: EventRescheduled, ReasonCode: reasonCode, ReasonText: reasonText,
		PreviousStartsAt: current.StartsAt, PreviousEndsAt: current.EndsAt,
		NewStartsAt: starts, NewEndsAt: ends,
	}, actorID, now)
	if err != nil {
		return Appointment{}, err
	}
	if err := s.audit(ctx, tx, actorID, "appointment.reschedule", id,
		audit.HashState(appointmentState(current)), appointmentEventState(moved, event)); err != nil {
		return Appointment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Appointment{}, fmt.Errorf("confirmar la reprogramación: %w", err)
	}
	return moved, nil
}

// Cancel cancela una cita agendada. La cita no se borra: queda marcada y su
// evento conserva quién la canceló, cuándo y por qué.
//
// Una cita en la que el paciente ya llegó no se cancela: la llegada es un hecho
// consumado y lo que corresponde es cerrarla contra la atención. Por eso solo se
// admite desde el estado agendado.
func (s *Service) Cancel(ctx context.Context, actorID, id int64, reasonCode, reasonText string) (Appointment, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Appointment{}, err
	}
	if current.Status != StatusScheduled {
		return Appointment{}, ErrNotScheduled
	}
	code, text, err := s.requireReason(ctx, "cancel", reasonCode, reasonText)
	if err != nil {
		return Appointment{}, err
	}
	return s.setStatus(ctx, actorID, current, StatusCancelled, EventCancelled,
		code, text, 0, "appointment.cancel")
}

// MarkNoShow registra que el paciente no asistió. Solo parte de una cita
// agendada y exige un motivo de la lista de inasistencias.
func (s *Service) MarkNoShow(ctx context.Context, actorID, id int64, reasonCode, reasonText string) (Appointment, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Appointment{}, err
	}
	if current.Status != StatusScheduled {
		return Appointment{}, ErrNotScheduled
	}
	code, text, err := s.requireReason(ctx, "no_show", reasonCode, reasonText)
	if err != nil {
		return Appointment{}, err
	}
	return s.setStatus(ctx, actorID, current, StatusNoShow, EventNoShow,
		code, text, 0, "appointment.no_show")
}

// MarkArrived registra la llegada del paciente. Solo parte de una cita agendada.
func (s *Service) MarkArrived(ctx context.Context, actorID, id int64) (Appointment, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return Appointment{}, err
	}
	if current.Status != StatusScheduled {
		return Appointment{}, ErrNotScheduled
	}
	return s.setStatus(ctx, actorID, current, StatusArrived, EventArrived,
		"", "", 0, "appointment.arrive")
}

// LinkEncounter enlaza la llegada del paciente con la atención que produjo y
// cierra la cita. Exige que la cita esté en estado "llegó" y que la atención
// pertenezca al mismo paciente: una cita no puede cerrarse contra la atención de
// otra persona. Una cita ya enlazada devuelve ErrAlreadyLinked.
func (s *Service) LinkEncounter(ctx context.Context, actorID, appointmentID, recordID int64) (Appointment, error) {
	current, err := s.Get(ctx, appointmentID)
	if err != nil {
		return Appointment{}, err
	}
	if current.LinkedRecordID != 0 {
		return Appointment{}, ErrAlreadyLinked
	}
	if current.Status != StatusArrived {
		return Appointment{}, ErrNotScheduled
	}
	if err := s.requireOwnRecord(ctx, current.PatientID, recordID); err != nil {
		return Appointment{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Appointment{}, fmt.Errorf("iniciar la transacción del cierre de la cita: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE appointments SET linked_record_id = ?, status = 'completed', updated_at = ?
		 WHERE id = ? AND status = 'arrived' AND linked_record_id IS NULL`,
		recordID, stamp(now), appointmentID)
	if err != nil {
		return Appointment{}, fmt.Errorf("cerrar la cita: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Appointment{}, fmt.Errorf("verificar el cierre de la cita: %w", err)
	}
	if affected == 0 {
		return Appointment{}, ErrAlreadyLinked
	}

	completed := current
	completed.LinkedRecordID = recordID
	completed.Status = StatusCompleted
	completed.UpdatedAt = now

	event, err := s.appendEvent(ctx, tx, completed, Event{
		Kind: EventCompleted, LinkedRecordID: recordID,
	}, actorID, now)
	if err != nil {
		return Appointment{}, err
	}
	if err := s.audit(ctx, tx, actorID, "appointment.complete", appointmentID,
		audit.HashState(appointmentState(current)), appointmentEventState(completed, event)); err != nil {
		return Appointment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Appointment{}, fmt.Errorf("confirmar el cierre de la cita: %w", err)
	}
	return completed, nil
}

// Professionals devuelve las cuentas activas que ejercen al menos una
// especialidad: son las únicas que pueden recibir una cita. Con un código de
// especialidad se acota a quienes la atienden. No expone credenciales ni datos
// administrativos: solo el nombre que la agenda necesita para elegir y filtrar.
func (s *Service) Professionals(ctx context.Context, specialtyCode string) ([]Professional, error) {
	query := `SELECT u.id, u.full_name,
			(SELECT GROUP_CONCAT(s.specialty_code, ',')
			   FROM user_specialties s WHERE s.user_id = u.id)
		FROM users u
		WHERE u.disabled_at IS NULL
		  AND EXISTS (SELECT 1 FROM user_specialties x WHERE x.user_id = u.id`
	args := []any{}
	if code := strings.TrimSpace(specialtyCode); code != "" {
		query += " AND x.specialty_code = ?"
		args = append(args, code)
	}
	query += ") ORDER BY u.full_name, u.id"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar los profesionales de la agenda: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Professional
	for rows.Next() {
		var (
			professional Professional
			specialties  sql.NullString
		)
		if err := rows.Scan(&professional.ID, &professional.FullName, &specialties); err != nil {
			return nil, fmt.Errorf("leer un profesional de la agenda: %w", err)
		}
		if specialties.Valid && specialties.String != "" {
			professional.Specialties = strings.Split(specialties.String, ",")
		}
		out = append(out, professional)
	}
	return out, rows.Err()
}

const availabilityColumns = `v.id, v.professional_id, v.starts_at, v.ends_at, v.notes,
	v.created_by, v.created_at, v.cancelled_by, v.cancelled_at, u.full_name`

const availabilityFrom = ` FROM availability_blocks v
	JOIN users u ON u.id = v.professional_id`

// Availability devuelve los bloques abiertos que solapan la ventana pedida,
// ordenados por inicio. professionalID igual a cero incluye a todos. Los
// bloques cerrados no se devuelven: ya no habilitan citas y su historia queda
// en la auditoría.
func (s *Service) Availability(ctx context.Context, from, to time.Time, professionalID int64) ([]Availability, error) {
	if from.IsZero() || to.IsZero() {
		return nil, fmt.Errorf("%w: la ventana de disponibilidad necesita un desde y un hasta", ErrInvalidAvailability)
	}
	if !to.After(from) {
		return nil, fmt.Errorf("%w: el hasta de la disponibilidad debe ser posterior al desde", ErrInvalidAvailability)
	}

	query := "SELECT " + availabilityColumns + availabilityFrom + `
		WHERE v.cancelled_at = '' AND v.starts_at < ? AND v.ends_at > ?`
	args := []any{instant(to), instant(from)}
	if professionalID > 0 {
		query += " AND v.professional_id = ?"
		args = append(args, professionalID)
	}
	query += " ORDER BY v.starts_at, v.id"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar la disponibilidad: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Availability
	for rows.Next() {
		block, err := scanAvailability(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, block)
	}
	return out, rows.Err()
}

// CreateAvailability habilita una ventana de agenda para el propio profesional.
// Rechaza un intervalo vacío o invertido y un bloque que se cruce con otro
// bloque abierto del mismo profesional. Dos bloques contiguos no se cruzan.
func (s *Service) CreateAvailability(ctx context.Context, actorID int64, in AvailabilityInput) (Availability, error) {
	starts, ends, _, err := normalizeInterval(in.StartsAt, in.EndsAt)
	if err != nil {
		return Availability{}, fmt.Errorf("%w: %v", ErrInvalidAvailability, err)
	}
	if err := s.requireActiveProfessional(ctx, actorID); err != nil {
		return Availability{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Availability{}, fmt.Errorf("iniciar la transacción de la disponibilidad: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx,
		`SELECT 1 FROM availability_blocks
		 WHERE professional_id = ? AND cancelled_at = '' AND starts_at < ? AND ends_at > ? LIMIT 1`,
		actorID, instant(ends), instant(starts)).Scan(&exists)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Availability{}, fmt.Errorf("verificar la disponibilidad del profesional: %w", err)
	}
	if err == nil {
		return Availability{}, fmt.Errorf("%w: ese horario ya está habilitado", ErrAvailabilityConflict)
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO availability_blocks (professional_id, starts_at, ends_at, notes, created_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		actorID, instant(starts), instant(ends), strings.TrimSpace(in.Notes), actorID, stamp(now))
	if err != nil {
		return Availability{}, fmt.Errorf("habilitar la agenda: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Availability{}, fmt.Errorf("obtener el id del bloque: %w", err)
	}

	block := Availability{
		ID: id, ProfessionalID: actorID, StartsAt: starts, EndsAt: ends,
		Notes: strings.TrimSpace(in.Notes), CreatedBy: actorID, CreatedAt: now,
	}
	if err := s.auditAvailability(ctx, tx, actorID, "appointment.availability.create", id, "", availabilityState(block)); err != nil {
		return Availability{}, err
	}
	if err := tx.Commit(); err != nil {
		return Availability{}, fmt.Errorf("confirmar la disponibilidad: %w", err)
	}
	return s.availabilityByID(ctx, id)
}

// CancelAvailability cierra un bloque abierto. No se borra: queda la marca de
// quién lo cerró y cuándo. Un bloque con citas vivas no se cierra, porque esas
// citas quedarían fuera de la agenda habilitada; primero se reprograman o se
// cancelan. Solo el propio profesional puede cerrar su bloque.
func (s *Service) CancelAvailability(ctx context.Context, actorID, id int64) (Availability, error) {
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Availability{}, fmt.Errorf("iniciar la transacción del cierre de disponibilidad: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	block, err := scanAvailability(tx.QueryRowContext(ctx,
		"SELECT "+availabilityColumns+availabilityFrom+" WHERE v.id = ?", id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Availability{}, ErrAvailabilityNotFound
		}
		return Availability{}, err
	}
	if block.ProfessionalID != actorID {
		return Availability{}, ErrAvailabilityForbidden
	}
	if !block.CancelledAt.IsZero() {
		return Availability{}, ErrAvailabilityClosed
	}

	var live int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM appointments
		 WHERE professional_id = ? AND status IN ('scheduled', 'arrived')
		   AND starts_at < ? AND ends_at > ?`,
		block.ProfessionalID, instant(block.EndsAt), instant(block.StartsAt)).Scan(&live); err != nil {
		return Availability{}, fmt.Errorf("contar las citas del bloque: %w", err)
	}
	if live > 0 {
		return Availability{}, fmt.Errorf("%w: hay %d cita(s) en ese horario", ErrAvailabilityInUse, live)
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE availability_blocks SET cancelled_by = ?, cancelled_at = ?
		 WHERE id = ? AND cancelled_at = ''`,
		actorID, stamp(now), id)
	if err != nil {
		return Availability{}, fmt.Errorf("cerrar la disponibilidad: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Availability{}, fmt.Errorf("verificar el cierre de la disponibilidad: %w", err)
	}
	if affected == 0 {
		return Availability{}, ErrAvailabilityClosed
	}

	closed := block
	closed.CancelledBy = actorID
	closed.CancelledAt = now
	if err := s.auditAvailability(ctx, tx, actorID, "appointment.availability.cancel", id,
		availabilityState(block), availabilityState(closed)); err != nil {
		return Availability{}, err
	}
	if err := tx.Commit(); err != nil {
		return Availability{}, fmt.Errorf("confirmar el cierre de la disponibilidad: %w", err)
	}
	return closed, nil
}

// checkAvailability exige que el intervalo de la cita quepa entero en un bloque
// abierto del profesional. Se llama dentro de la transacción que escribe la
// cita para que el bloque no se cierre entre la verificación y el INSERT.
func (s *Service) checkAvailability(ctx context.Context, q queryer, professionalID int64, starts, ends time.Time) error {
	if professionalID <= 0 {
		return fmt.Errorf("%w: falta el profesional de la cita", ErrInvalidAppointment)
	}
	var exists int
	err := q.QueryRowContext(ctx,
		`SELECT 1 FROM availability_blocks
		 WHERE professional_id = ? AND cancelled_at = ''
		   AND starts_at <= ? AND ends_at >= ? LIMIT 1`,
		professionalID, instant(starts), instant(ends)).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoAvailability
		}
		return fmt.Errorf("verificar la disponibilidad de la cita: %w", err)
	}
	return nil
}

// availabilityByID relee un bloque con el nombre del profesional resuelto.
func (s *Service) availabilityByID(ctx context.Context, id int64) (Availability, error) {
	block, err := scanAvailability(s.db.QueryRowContext(ctx,
		"SELECT "+availabilityColumns+availabilityFrom+" WHERE v.id = ?", id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Availability{}, ErrAvailabilityNotFound
		}
		return Availability{}, err
	}
	return block, nil
}

// requireActiveProfessional verifica que la cuenta pueda habilitar agenda. Un
// usuario deshabilitado ya no atiende: no puede abrir disponibilidad nueva.
func (s *Service) requireActiveProfessional(ctx context.Context, id int64) error {
	var exists int
	err := s.db.QueryRowContext(ctx,
		"SELECT 1 FROM users WHERE id = ? AND disabled_at IS NULL", id).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: el profesional indicado no existe o está deshabilitado", ErrInvalidAvailability)
		}
		return fmt.Errorf("comprobar el profesional de la disponibilidad: %w", err)
	}
	return nil
}

// Reasons devuelve los motivos activos de un tipo, en el orden de la lista
// cerrada. El tipo es "cancel", "no_show" o "reschedule".
func (s *Service) Reasons(ctx context.Context, kind string) ([]Reason, error) {
	switch kind {
	case "cancel", "no_show", "reschedule":
	default:
		return nil, fmt.Errorf("%w: el tipo de motivo %q no existe", ErrInvalidReason, kind)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, label, kind, position FROM appointment_reasons
		 WHERE kind = ? AND active = 1 ORDER BY position, code`, kind)
	if err != nil {
		return nil, fmt.Errorf("consultar los motivos de la agenda: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Reason
	for rows.Next() {
		var reason Reason
		if err := rows.Scan(&reason.Code, &reason.Label, &reason.Kind, &reason.Position); err != nil {
			return nil, fmt.Errorf("leer un motivo de la agenda: %w", err)
		}
		out = append(out, reason)
	}
	return out, rows.Err()
}

// setStatus aplica un cambio de estado simple —cancelación, inasistencia,
// llegada— en una transacción, con su evento y su auditoría.
func (s *Service) setStatus(ctx context.Context, actorID int64, current Appointment, status Status, kind EventKind,
	reasonCode, reasonText string, linkedRecordID int64, action string) (Appointment, error) {
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Appointment{}, fmt.Errorf("iniciar la transacción del cambio de estado de la cita: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		"UPDATE appointments SET status = ?, updated_at = ? WHERE id = ? AND status = 'scheduled'",
		string(status), stamp(now), current.ID)
	if err != nil {
		return Appointment{}, fmt.Errorf("cambiar el estado de la cita: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Appointment{}, fmt.Errorf("verificar el cambio de estado de la cita: %w", err)
	}
	if affected == 0 {
		return Appointment{}, ErrNotScheduled
	}

	updated := current
	updated.Status = status
	updated.UpdatedAt = now

	event, err := s.appendEvent(ctx, tx, updated, Event{
		Kind: kind, ReasonCode: reasonCode, ReasonText: reasonText, LinkedRecordID: linkedRecordID,
	}, actorID, now)
	if err != nil {
		return Appointment{}, err
	}
	if err := s.audit(ctx, tx, actorID, action, current.ID,
		audit.HashState(appointmentState(current)), appointmentEventState(updated, event)); err != nil {
		return Appointment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Appointment{}, fmt.Errorf("confirmar el cambio de estado de la cita: %w", err)
	}
	return updated, nil
}

// appendEvent agrega un evento a la historia de la cita con el sello del
// servidor. occurred_at nunca viene del llamador.
func (s *Service) appendEvent(ctx context.Context, tx *sql.Tx, appt Appointment, event Event, actorID int64, now time.Time) (Event, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO appointment_events (appointment_id, kind, actor_id, occurred_at, reason_code, reason_text,
			previous_starts_at, new_starts_at, previous_ends_at, new_ends_at, linked_record_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		appt.ID, string(event.Kind), actorID, stamp(now), event.ReasonCode, event.ReasonText,
		instantOrEmpty(event.PreviousStartsAt), instantOrEmpty(event.NewStartsAt),
		instantOrEmpty(event.PreviousEndsAt), instantOrEmpty(event.NewEndsAt),
		nullableID(event.LinkedRecordID))
	if err != nil {
		return Event{}, fmt.Errorf("registrar el evento de la cita: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Event{}, fmt.Errorf("obtener el id del evento de la cita: %w", err)
	}
	event.ID = id
	event.AppointmentID = appt.ID
	event.ActorID = actorID
	event.OccurredAt = now
	return event, nil
}

// queryer es lo que comparten *sql.DB y *sql.Tx para consultar. Permite hacer la
// verificación de conflictos dentro de la transacción que escribe la cita.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// checkConflict detecta citas vivas superpuestas. Hay dos choques distintos: el
// profesional ya tiene una cita en ese horario, o el paciente ya está agendado
// con otro profesional. Ambos usan ErrAppointmentConflict, pero el mensaje los
// distingue para que la interfaz pueda explicar cuál de los dos es.
//
// La condición de solapamiento es starts_at < otro.ends_at AND ends_at >
// otro.starts_at: dos citas contiguas (10:00-10:30 y 10:30-11:00) no chocan.
// Solo las citas vivas (agendadas o con llegada) bloquean; una cancelada, una
// inasistencia o una cita cerrada liberan el horario.
//
// q debe ser la transacción que va a escribir la cita: verificar fuera de ella
// dejaría una ventana en la que dos altas simultáneas ven el horario libre.
func (s *Service) checkConflict(ctx context.Context, q queryer, patientID, professionalID int64, starts, ends time.Time, excludeID int64) error {
	const liveStatuses = `status IN ('scheduled', 'arrived')`
	const overlap = `starts_at < ? AND ends_at > ?`

	var exists int
	err := q.QueryRowContext(ctx,
		"SELECT 1 FROM appointments WHERE professional_id = ? AND id <> ? AND "+liveStatuses+
			" AND "+overlap+" LIMIT 1",
		professionalID, excludeID, instant(ends), instant(starts)).Scan(&exists)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("verificar el horario del profesional: %w", err)
	}
	if err == nil {
		return fmt.Errorf("%w: el profesional ya tiene una cita en ese horario", ErrAppointmentConflict)
	}

	err = q.QueryRowContext(ctx,
		"SELECT 1 FROM appointments WHERE patient_id = ? AND id <> ? AND "+liveStatuses+
			" AND "+overlap+" LIMIT 1",
		patientID, excludeID, instant(ends), instant(starts)).Scan(&exists)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("verificar el horario del paciente: %w", err)
	}
	if err == nil {
		return fmt.Errorf("%w: el paciente ya tiene una cita en ese horario", ErrAppointmentConflict)
	}
	return nil
}

// requireReason valida que el código pertenezca a la lista cerrada activa del
// tipo indicado. "otro" exige texto libre: un motivo que no se puede contar no
// sirve para reportar, pero un "otro" sin explicación tampoco sirve para
// responderle al paciente.
func (s *Service) requireReason(ctx context.Context, kind, code, text string) (string, string, error) {
	code = strings.TrimSpace(code)
	text = strings.TrimSpace(text)
	if code == "" {
		return "", "", fmt.Errorf("%w: el motivo es obligatorio", ErrInvalidReason)
	}

	var exists int
	err := s.db.QueryRowContext(ctx,
		"SELECT 1 FROM appointment_reasons WHERE kind = ? AND code = ? AND active = 1", kind, code).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", fmt.Errorf("%w: %q no es un motivo de %s", ErrInvalidReason, code, kind)
		}
		return "", "", fmt.Errorf("verificar el motivo de la cita: %w", err)
	}
	if code == "otro" && text == "" {
		return "", "", fmt.Errorf("%w: el motivo \"otro\" exige explicar cuál", ErrInvalidReason)
	}
	return code, text, nil
}

// requirePatient verifica que exista el paciente antes de agendar.
func (s *Service) requirePatient(ctx context.Context, patientID int64) error {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM patients WHERE id = ?", patientID).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: el paciente indicado no existe", ErrInvalidAppointment)
		}
		return fmt.Errorf("comprobar el paciente de la cita: %w", err)
	}
	return nil
}

// requireProfessional verifica que exista el profesional antes de agendar.
func (s *Service) requireProfessional(ctx context.Context, professionalID int64) error {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", professionalID).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: el profesional indicado no existe", ErrInvalidAppointment)
		}
		return fmt.Errorf("comprobar el profesional de la cita: %w", err)
	}
	return nil
}

// requireOwnRecord verifica que la atención exista y pertenezca al paciente de
// la cita. Enlazar la atención de otra persona mezclaría dos historias.
func (s *Service) requireOwnRecord(ctx context.Context, patientID, recordID int64) error {
	var recordPatient int64
	err := s.db.QueryRowContext(ctx,
		"SELECT patient_id FROM clinical_records WHERE id = ?", recordID).Scan(&recordPatient)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: la atención indicada no existe", ErrInvalidAppointment)
		}
		return fmt.Errorf("comprobar la atención de la cita: %w", err)
	}
	if recordPatient != patientID {
		return fmt.Errorf("%w: la atención pertenece a otro paciente", ErrInvalidAppointment)
	}
	return nil
}

// auditAvailability registra el alta o el cierre de un bloque. La entidad es
// distinta de la cita: un bloque no tiene historia propia, pero su creación y
// cierre quedan en la auditoría del consultorio.
func (s *Service) auditAvailability(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, beforeState, afterState string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "availability",
		EntityID:   strconv.FormatInt(id, 10),
		BeforeHash: audit.HashState(beforeState),
		AfterHash:  audit.HashState(afterState),
		Details:    afterState,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la disponibilidad: %w", err)
	}
	return nil
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, actorID int64, action string, id int64, beforeHash, afterState string) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "appointment",
		EntityID:   strconv.FormatInt(id, 10),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(afterState),
		Details:    afterState,
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría de la cita: %w", err)
	}
	return nil
}

func scanAppointment(row interface{ Scan(dest ...any) error }) (Appointment, error) {
	var (
		appt      Appointment
		status    string
		starts    string
		ends      string
		linked    sql.NullInt64
		createdAt string
		updatedAt string
	)
	if err := row.Scan(&appt.ID, &appt.PatientID, &appt.ProfessionalID, &starts, &ends, &appt.DurationMinutes, &status,
		&appt.Notes, &appt.SpecialtyCode, &linked, &appt.CreatedBy, &createdAt, &updatedAt,
		&appt.PatientName, &appt.ProfessionalName); err != nil {
		return Appointment{}, fmt.Errorf("leer una cita: %w", err)
	}
	appt.Status = Status(status)
	appt.StartsAt = parseTime(starts)
	appt.EndsAt = parseTime(ends)
	if linked.Valid {
		appt.LinkedRecordID = linked.Int64
	}
	appt.CreatedAt = parseTime(createdAt)
	appt.UpdatedAt = parseTime(updatedAt)
	return appt, nil
}

func scanAvailability(row interface{ Scan(dest ...any) error }) (Availability, error) {
	var (
		block       Availability
		starts      string
		ends        string
		createdAt   string
		cancelledBy sql.NullInt64
		cancelledAt string
	)
	if err := row.Scan(&block.ID, &block.ProfessionalID, &starts, &ends, &block.Notes,
		&block.CreatedBy, &createdAt, &cancelledBy, &cancelledAt, &block.ProfessionalName); err != nil {
		return Availability{}, fmt.Errorf("leer un bloque de disponibilidad: %w", err)
	}
	block.StartsAt = parseTime(starts)
	block.EndsAt = parseTime(ends)
	block.CreatedAt = parseTime(createdAt)
	if cancelledBy.Valid {
		block.CancelledBy = cancelledBy.Int64
	}
	block.CancelledAt = parseTime(cancelledAt)
	return block, nil
}

func scanEvent(row interface{ Scan(dest ...any) error }) (Event, error) {
	var (
		event      Event
		kind       string
		occurredAt string
		prevStart  string
		newStart   string
		prevEnd    string
		newEnd     string
		linked     sql.NullInt64
	)
	if err := row.Scan(&event.ID, &event.AppointmentID, &kind, &event.ActorID, &occurredAt,
		&event.ReasonCode, &event.ReasonText, &prevStart, &newStart, &prevEnd, &newEnd, &linked,
		&event.ActorName); err != nil {
		return Event{}, fmt.Errorf("leer un evento de la cita: %w", err)
	}
	event.Kind = EventKind(kind)
	event.OccurredAt = parseTime(occurredAt)
	event.PreviousStartsAt = parseTime(prevStart)
	event.NewStartsAt = parseTime(newStart)
	event.PreviousEndsAt = parseTime(prevEnd)
	event.NewEndsAt = parseTime(newEnd)
	if linked.Valid {
		event.LinkedRecordID = linked.Int64
	}
	return event, nil
}

// normalizeInterval normaliza el intervalo a UTC y al segundo, y lo valida. Se
// normaliza antes de validar para que lo validado sea exactamente lo guardado:
// con la fracción de segundo recortada, dos instantes distintos podrían quedar
// iguales. Un intervalo que no dura al menos un minuto no es una cita.
func normalizeInterval(startsAt, endsAt time.Time) (time.Time, time.Time, int, error) {
	if startsAt.IsZero() || endsAt.IsZero() {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("%w: la cita necesita un inicio y un fin", ErrInvalidAppointment)
	}
	starts := startsAt.UTC().Truncate(time.Second)
	ends := endsAt.UTC().Truncate(time.Second)
	if !ends.After(starts) {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("%w: el fin de la cita debe ser posterior al inicio", ErrInvalidAppointment)
	}
	minutes := int(ends.Sub(starts) / time.Minute)
	if minutes <= 0 {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("%w: la cita debe durar al menos un minuto", ErrInvalidAppointment)
	}
	return starts, ends, minutes, nil
}

// appointmentState es la vista auditable de una cita.
func appointmentState(a Appointment) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"professional_id":%d,"starts_at":%q,"ends_at":%q,"status":%q,"linked_record_id":%d}`,
		a.ID, a.PatientID, a.ProfessionalID, instant(a.StartsAt), instant(a.EndsAt), a.Status, a.LinkedRecordID)
}

// availabilityState es la vista auditable de un bloque de disponibilidad.
func availabilityState(v Availability) string {
	return fmt.Sprintf(`{"id":%d,"professional_id":%d,"starts_at":%q,"ends_at":%q,"cancelled_by":%d,"cancelled_at":%q}`,
		v.ID, v.ProfessionalID, instant(v.StartsAt), instant(v.EndsAt), v.CancelledBy, instantOrEmpty(v.CancelledAt))
}

// appointmentEventState agrega al estado de la cita el evento recién escrito, de
// modo que la auditoría conserve el motivo y, si hubo, el intervalo anterior.
func appointmentEventState(a Appointment, e Event) string {
	return fmt.Sprintf(`%s,"event":{"kind":%q,"reason_code":%q,"reason_text":%q,"previous_starts_at":%q,"new_starts_at":%q,"linked_record_id":%d}`,
		strings.TrimSuffix(appointmentState(a), "}"), e.Kind, e.ReasonCode, e.ReasonText,
		instantOrEmpty(e.PreviousStartsAt), instantOrEmpty(e.NewStartsAt), e.LinkedRecordID)
}

// stamp formatea una marca de tiempo del servidor en UTC, con la precisión de
// RFC3339Nano, igual que el resto de la aplicación. Nunca viene del cliente.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// instant formatea un instante agendado en UTC, al segundo y con ancho fijo.
// Las consultas de solapamiento y el CHECK comparan estas columnas como texto,
// así que el ancho fijo es lo que hace que el orden lexicográfico coincida con
// el orden temporal. La fracción variable de RFC3339Nano rompería esa igualdad.
func instant(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

// instantOrEmpty formatea un instante agendado opcional; el cero se guarda como
// cadena vacía, igual que el valor por defecto de las columnas.
func instantOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return instant(t)
}

func parseTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	return time.Time{}
}

func nullableID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
