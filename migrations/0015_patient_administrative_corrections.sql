-- 0015_patient_administrative_corrections.sql
--
-- Corrección de los datos administrativos a solicitud del titular
-- (Ley 1581, art. 8 y 24.3: el titular tiene derecho a rectificar sus datos).
--
-- Principios que este esquema hace cumplir:
--   * La corrección responde a una solicitud. Se registra quién la pidió
--     ("titular", "representante", ...) y el motivo, porque la corrección debe
--     poder probarse frente al titular como respuesta a su pedido.
--   * Corrige solo datos administrativos (identificación y contacto). Nunca
--     toca la historia clínica: la ficha administrativa es mutable, el acto
--     clínico no. Rectificar un teléfono no es rectificar un acto clínico.
--   * El registro de la corrección es inmutable. Guarda el antes y el después
--     de cada dato corregido y no puede editarse ni eliminarse; si hay que
--     rehacer una corrección, se registra otra.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE patient_administrative_corrections (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id   INTEGER NOT NULL REFERENCES patients (id),
    -- Quién pidió la corrección: "titular", "representante", ...
    requested_by TEXT    NOT NULL CHECK (requested_by <> ''),
    -- El motivo o la solicitud tal como la formuló quien la pidió.
    reason       TEXT    NOT NULL CHECK (reason <> ''),
    -- Usuario que aplicó la corrección sobre la ficha.
    corrected_by INTEGER NOT NULL,
    created_at   TEXT    NOT NULL
);

CREATE INDEX idx_patient_admin_corrections_patient ON patient_administrative_corrections (patient_id);

CREATE TRIGGER trg_patient_admin_corrections_no_update
BEFORE UPDATE ON patient_administrative_corrections
BEGIN
    SELECT RAISE(ABORT, 'una corrección administrativa registrada no puede modificarse');
END;

CREATE TRIGGER trg_patient_admin_corrections_no_delete
BEFORE DELETE ON patient_administrative_corrections
BEGIN
    SELECT RAISE(ABORT, 'una corrección administrativa registrada no puede eliminarse');
END;

-- Detalle inmutable de cada corrección: un dato corregido por fila, con su antes
-- y su después, para conservar la trazabilidad de la rectificación.
CREATE TABLE patient_administrative_correction_changes (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    correction_id INTEGER NOT NULL REFERENCES patient_administrative_corrections (id),
    -- Clave del dato corregido: una columna administrativa o la clave de un
    -- campo configurable del catálogo.
    field_key     TEXT    NOT NULL CHECK (field_key <> ''),
    field_label   TEXT    NOT NULL DEFAULT '',
    before_value  TEXT    NOT NULL DEFAULT '',
    after_value   TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX idx_patient_admin_correction_changes_correction ON patient_administrative_correction_changes (correction_id);

CREATE TRIGGER trg_patient_admin_correction_changes_no_update
BEFORE UPDATE ON patient_administrative_correction_changes
BEGIN
    SELECT RAISE(ABORT, 'el detalle de una corrección administrativa no puede modificarse');
END;

CREATE TRIGGER trg_patient_admin_correction_changes_no_delete
BEFORE DELETE ON patient_administrative_correction_changes
BEGIN
    SELECT RAISE(ABORT, 'el detalle de una corrección administrativa no puede eliminarse');
END;
