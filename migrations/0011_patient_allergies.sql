-- 0011_patient_allergies.sql
--
-- Alergias del paciente (Resolución 1995 de Colombia: parte de la historia clínica).
-- Principios:
--   * Una alergia registrada es inmutable: no puede editarse ni eliminarse.
--   * Dejar de considerar vigente una alergia no borra: la resolución vive en una
--     tabla aparte, también inmutable, conservando el registro y el momento.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE patient_allergies (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    substance     TEXT    NOT NULL,
    reaction      TEXT    NOT NULL DEFAULT '',
    notes         TEXT    NOT NULL DEFAULT '',
    registered_by INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

CREATE INDEX idx_patient_allergies_patient ON patient_allergies (patient_id);

CREATE TRIGGER trg_patient_allergies_no_update
BEFORE UPDATE ON patient_allergies
BEGIN
    SELECT RAISE(ABORT, 'una alergia registrada no puede modificarse: resuélvala');
END;

CREATE TRIGGER trg_patient_allergies_no_delete
BEFORE DELETE ON patient_allergies
BEGIN
    SELECT RAISE(ABORT, 'una alergia registrada no puede eliminarse: resuélvala');
END;

CREATE TABLE patient_allergy_resolutions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    allergy_id INTEGER NOT NULL UNIQUE REFERENCES patient_allergies (id),
    patient_id INTEGER NOT NULL REFERENCES patients (id),
    reason     TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT   NOT NULL
);

CREATE TRIGGER trg_patient_allergy_resolutions_no_update
BEFORE UPDATE ON patient_allergy_resolutions
BEGIN
    SELECT RAISE(ABORT, 'una resolución registrada no puede modificarse');
END;

CREATE TRIGGER trg_patient_allergy_resolutions_no_delete
BEFORE DELETE ON patient_allergy_resolutions
BEGIN
    SELECT RAISE(ABORT, 'una resolución registrada no puede eliminarse');
END;
