-- 0012_patient_history.sql
--
-- Antecedentes personales, familiares y quirúrgicos del paciente, más su medicación habitual (Resolución 1995 de Colombia: parte de la historia clínica).
-- Principios:
--   * Un antecedente registrado es inmutable: no puede editarse ni eliminarse.
--   * Dejar de considerar vigente un antecedente no borra: la resolución vive en una
--     tabla aparte, también inmutable, conservando el registro y el momento.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE patient_history (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    category      TEXT    NOT NULL CHECK (category IN ('personal', 'familiar', 'quirurgico', 'medicacion')),
    description   TEXT    NOT NULL,
    detail        TEXT    NOT NULL DEFAULT '',
    registered_by INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

CREATE INDEX idx_patient_history_patient ON patient_history (patient_id);

CREATE TRIGGER trg_patient_history_no_update
BEFORE UPDATE ON patient_history
BEGIN
    SELECT RAISE(ABORT, 'un antecedente registrado no puede modificarse: resuélvalo');
END;

CREATE TRIGGER trg_patient_history_no_delete
BEFORE DELETE ON patient_history
BEGIN
    SELECT RAISE(ABORT, 'un antecedente registrado no puede eliminarse: resuélvalo');
END;

CREATE TABLE patient_history_resolutions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    history_id  INTEGER NOT NULL UNIQUE REFERENCES patient_history (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

CREATE TRIGGER trg_patient_history_resolutions_no_update
BEFORE UPDATE ON patient_history_resolutions
BEGIN
    SELECT RAISE(ABORT, 'una resolución registrada no puede modificarse');
END;

CREATE TRIGGER trg_patient_history_resolutions_no_delete
BEFORE DELETE ON patient_history_resolutions
BEGIN
    SELECT RAISE(ABORT, 'una resolución registrada no puede eliminarse');
END;
