-- 0022_history_deliveries.sql
--
-- Constancia de entrega de una copia de la historia clínica (Ley 1581 de 2012,
-- art. 24.1).
--
-- Principios que este esquema hace cumplir:
--   * La copia se entrega al titular o a su representante, de forma gratuita y
--     en formato electrónico. El medio queda registrado porque también forma
--     parte de la prueba.
--   * La constancia dice qué se entregó: alcance total o parcial, período,
--     cantidad de atenciones y de adjuntos, y las huellas del contenido clínico
--     y del archivo entregado. Con eso se puede comprobar que la copia es la que
--     se registró y que no se alteró después.
--   * Los datos del paciente y del receptor se congelan al entregar. Un cambio
--     posterior de la ficha no reescribe la constancia.
--   * La fila es append-only: una entrega no se corrige ni se borra. Si hubo un
--     error, se registra otra entrega y la anterior queda a la vista.
--   * El paciente y el usuario que entrega deben existir. La base lo exige con
--     claves foráneas, no solo el servicio.

CREATE TABLE history_deliveries (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id             INTEGER NOT NULL REFERENCES patients (id),
    -- Identidad del paciente congelada al entregar la copia.
    patient_name           TEXT    NOT NULL,
    patient_document       TEXT    NOT NULL DEFAULT '',
    -- Alcance: toda la historia o un período concreto.
    scope                  TEXT    NOT NULL CHECK (scope IN ('total', 'parcial')),
    from_date              TEXT    NOT NULL DEFAULT '',
    to_date                TEXT    NOT NULL DEFAULT '',
    -- Qué contenía la copia. Una copia sin atenciones firmadas no se registra.
    record_count           INTEGER NOT NULL CHECK (record_count > 0),
    attachment_count       INTEGER NOT NULL CHECK (attachment_count >= 0),
    records_hash           TEXT    NOT NULL,
    -- Huella y tamaño del archivo ZIP entregado (PDF de la historia + adjuntos).
    content_sha256         TEXT    NOT NULL,
    content_size           INTEGER NOT NULL CHECK (content_size > 0),
    -- A quién se entregó y en qué calidad.
    recipient_name         TEXT    NOT NULL,
    recipient_document     TEXT    NOT NULL DEFAULT '',
    recipient_relationship TEXT    NOT NULL CHECK (recipient_relationship IN ('titular', 'representante')),
    medium                 TEXT    NOT NULL CHECK (medium IN ('electronico', 'impreso')),
    notes                  TEXT    NOT NULL DEFAULT '',
    delivered_by           INTEGER NOT NULL REFERENCES users (id),
    delivered_at           TEXT    NOT NULL,
    CHECK (length(trim(patient_name)) > 0),
    CHECK (length(trim(recipient_name)) > 0),
    CHECK (length(records_hash) = 64),
    CHECK (length(content_sha256) = 64),
    -- Un alcance total no lleva fechas; uno parcial las exige y las ordena.
    CHECK (
        (scope = 'total' AND from_date = '' AND to_date = '') OR
        (scope = 'parcial' AND from_date <> '' AND to_date <> '' AND from_date <= to_date)
    )
);

CREATE INDEX idx_history_deliveries_patient
    ON history_deliveries (patient_id, delivered_at, id);

CREATE INDEX idx_history_deliveries_delivered_at
    ON history_deliveries (delivered_at);

CREATE TRIGGER trg_history_deliveries_no_update
BEFORE UPDATE ON history_deliveries
BEGIN
    SELECT RAISE(ABORT, 'una constancia de copia no se modifica: se registra otra entrega');
END;

CREATE TRIGGER trg_history_deliveries_no_delete
BEFORE DELETE ON history_deliveries
BEGIN
    SELECT RAISE(ABORT, 'una constancia de copia no se elimina');
END;
