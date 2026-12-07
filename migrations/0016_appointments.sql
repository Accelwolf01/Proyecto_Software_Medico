-- 0016_appointments.sql
--
-- Agenda de citas.
--
-- Principios que este esquema hace cumplir:
--   * Una cita no se elimina. Cancelar, reprogramar, registrar la llegada, la
--     inasistencia o el cierre son eventos que se agregan a appointment_events,
--     con su actor, su motivo y la marca de tiempo del servidor. Un disparador
--     rechaza el DELETE sobre appointments: la cita cancelada nunca desaparece.
--   * appointments.status es una caché del último evento, mantenida en la misma
--     transacción que lo agrega. Sirve para consultar la agenda sin leer todo el
--     historial; la fuente de verdad es appointment_events.
--   * Los motivos viven en datos (appointment_reasons), no en el código, para
--     que el dueño del consultorio pueda contarlos y reportarlos. La lista
--     cerrada es la que se puede contar; el código "otro" exige texto libre.
--   * La agenda es ajena a la zona horaria del consultorio. Los instantes se
--     guardan en UTC y las consultas reciben un desde y un hasta explícitos: la
--     interfaz calcula los límites del día local.
--   * El intervalo agendado se normaliza a UTC y al segundo, y se guarda en
--     RFC3339 con ancho fijo. Así la comparación lexicográfica del CHECK y de
--     las consultas de solapamiento ordena igual que el tiempo; con la fracción
--     variable de RFC3339Nano, "10:00:00.1Z" quedaría después de
--     "10:00:00.123Z" al comparar como texto.
--   * La hora de una cita la provee quien agenda (una persona fija "martes a las
--     10:00"). Las marcas de creación y de evento las sella el servidor en Go,
--     en UTC: nunca se acepta un "ahora" provisto por el cliente.

CREATE TABLE appointments (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    -- Profesional que atiende la cita. Es un usuario del sistema.
    professional_id  INTEGER NOT NULL REFERENCES users (id),
    -- Intervalo agendado, en UTC. Lo provee quien agenda, no el reloj del
    -- servidor; por eso no se compara con "ahora" al crear (se permite cargar
    -- citas pasadas para reconstruir la agenda).
    starts_at        TEXT    NOT NULL,
    ends_at          TEXT    NOT NULL,
    duration_minutes INTEGER NOT NULL CHECK (duration_minutes > 0),
    -- Caché del último evento. La historia completa vive en appointment_events.
    status           TEXT    NOT NULL DEFAULT 'scheduled'
                     CHECK (status IN ('scheduled', 'arrived', 'cancelled', 'no_show', 'completed')),
    notes            TEXT    NOT NULL DEFAULT '',
    -- Código libre de especialidad, a propósito sin clave foránea: desactivar
    -- una especialidad del catálogo no puede romper la historia de la agenda.
    specialty_code   TEXT    NOT NULL DEFAULT '',
    -- Atención que produjo la llegada del paciente. Nulo hasta que se enlaza.
    linked_record_id INTEGER REFERENCES clinical_records (id),
    created_by       INTEGER NOT NULL REFERENCES users (id),
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL,
    -- Una cita con fin anterior o igual al inicio no entra. Con los instantes
    -- normalizados a ancho fijo, la comparación de texto ordena como el tiempo.
    CHECK (ends_at > starts_at)
);

-- La agenda se lee por profesional y por paciente, y se filtra por estado.
CREATE INDEX idx_appointments_professional_starts ON appointments (professional_id, starts_at);
CREATE INDEX idx_appointments_patient_starts ON appointments (patient_id, starts_at);
CREATE INDEX idx_appointments_status ON appointments (status);

CREATE TRIGGER trg_appointments_no_delete
BEFORE DELETE ON appointments
BEGIN
    SELECT RAISE(ABORT, 'una cita no se elimina: se cancela con un evento');
END;

-- Historia de la cita. Solo se agregan filas: es la fuente de verdad del estado.
-- Los eventos "created" y "rescheduled" llevan el intervalo nuevo; "rescheduled"
-- lleva además el anterior. El resto de los eventos no cambia el intervalo.
CREATE TABLE appointment_events (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    appointment_id     INTEGER NOT NULL REFERENCES appointments (id),
    kind               TEXT    NOT NULL
                       CHECK (kind IN ('created', 'rescheduled', 'cancelled', 'no_show', 'arrived', 'completed')),
    actor_id           INTEGER NOT NULL REFERENCES users (id),
    -- Sello del servidor, en UTC. Nunca proviene del cliente.
    occurred_at        TEXT    NOT NULL,
    reason_code        TEXT    NOT NULL DEFAULT '',
    reason_text        TEXT    NOT NULL DEFAULT '',
    previous_starts_at TEXT    NOT NULL DEFAULT '',
    new_starts_at      TEXT    NOT NULL DEFAULT '',
    previous_ends_at   TEXT    NOT NULL DEFAULT '',
    new_ends_at        TEXT    NOT NULL DEFAULT '',
    linked_record_id   INTEGER REFERENCES clinical_records (id)
);

CREATE INDEX idx_appointment_events_appointment ON appointment_events (appointment_id);

CREATE TRIGGER trg_appointment_events_no_update
BEFORE UPDATE ON appointment_events
BEGIN
    SELECT RAISE(ABORT, 'un evento de la cita no puede modificarse: la agenda es aditiva');
END;

CREATE TRIGGER trg_appointment_events_no_delete
BEFORE DELETE ON appointment_events
BEGIN
    SELECT RAISE(ABORT, 'un evento de la cita no puede eliminarse: la agenda es aditiva');
END;

-- Catálogo de motivos. El código se repite entre tipos ("otro" existe en los
-- tres), así que la unicidad es por tipo: UNIQUE (kind, code).
CREATE TABLE appointment_reasons (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    code     TEXT    NOT NULL,
    kind     TEXT    NOT NULL CHECK (kind IN ('cancel', 'no_show', 'reschedule')),
    label    TEXT    NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    active   INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    UNIQUE (kind, code)
);

CREATE INDEX idx_appointment_reasons_kind ON appointment_reasons (kind, position);

INSERT INTO appointment_reasons (code, kind, label, position, active) VALUES
    ('paciente_no_puede', 'cancel', 'El paciente no puede asistir', 0, 1),
    ('profesional_no_disponible', 'cancel', 'El profesional no está disponible', 1, 1),
    ('error_de_agenda', 'cancel', 'Error de agenda', 2, 1),
    ('otro', 'cancel', 'Otro motivo', 3, 1),
    ('no_asistio', 'no_show', 'No asistió sin aviso', 0, 1),
    ('aviso_tardio', 'no_show', 'Avisó después del horario', 1, 1),
    ('otro', 'no_show', 'Otro motivo', 2, 1),
    ('solicitud_del_paciente', 'reschedule', 'Solicitud del paciente', 0, 1),
    ('cambio_del_profesional', 'reschedule', 'Cambio del profesional', 1, 1),
    ('otro', 'reschedule', 'Otro motivo', 2, 1);
