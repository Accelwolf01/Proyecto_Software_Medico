-- 0006_patients.sql
--
-- Ficha administrativa del paciente.
--
-- Principios que este esquema hace cumplir:
--   * Esta tabla guarda datos administrativos y mutables (nombre, documento,
--     contacto). La información clínica es aditiva e inmutable y llega en la
--     fase clínica: no vive acá.
--   * Los campos configurables del consultorio se guardan en la columna JSON
--     field_values. Agregar un campo no requiere tocar el esquema.
--   * Deshabilitar, nunca eliminar. Un paciente deshabilitado conserva su fila;
--     deja de aparecer en las listas por defecto.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE patients (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    full_name               TEXT    NOT NULL,
    document_type           TEXT    NOT NULL DEFAULT '',
    document_number         TEXT    NOT NULL DEFAULT '',
    -- Fecha de nacimiento en formato YYYY-MM-DD. Vacío si no se conoce.
    birth_date              TEXT    NOT NULL DEFAULT '',
    phone                   TEXT    NOT NULL DEFAULT '',
    address                 TEXT    NOT NULL DEFAULT '',
    email                   TEXT    NOT NULL DEFAULT '',
    emergency_contact_name  TEXT    NOT NULL DEFAULT '',
    emergency_contact_phone TEXT    NOT NULL DEFAULT '',
    -- Valores de los campos configurables, en JSON. Solo contiene claves que
    -- existen en field_defs.
    field_values            TEXT    NOT NULL DEFAULT '{}',
    -- Un paciente deshabilitado conserva su fila; deja de ofrecerse.
    disabled_at             TEXT,
    created_at              TEXT    NOT NULL,
    updated_at              TEXT    NOT NULL
);

-- El documento identifica a la persona: no puede repetirse. Se permite repetir
-- el documento vacío porque varios pacientes pueden no tenerlo cargado todavía.
CREATE UNIQUE INDEX idx_patients_document_unique
    ON patients (document_number)
    WHERE document_number <> '';

CREATE INDEX idx_patients_full_name ON patients (full_name);
