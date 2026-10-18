-- 0008_clinical_records.sql
--
-- Historia clínica: el registro de atención (encuentro) y su corrección.
--
-- Principios que este esquema hace cumplir:
--   * Aditivo. Una atención se agrega, nunca se pisa. Corregir es agregar una
--     nota aclaratoria que referencia al registro original por su id; el
--     original queda intacto.
--   * Borrador y firma. Un registro nace en borrador (signed_at NULL) y es
--     editable mientras lo esté. Al firmarlo se sella quién y cuándo, y a partir
--     de ahí es inmutable de por vida (ese rechazo lo agrega la migración 0009).
--   * Estructura forzada de la corrección (Resolución 1995, art. 18): una
--     corrección debe decir qué decía, qué debía decir y por qué. Sin los tres
--     campos no se guarda.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.
--
-- Los campos chain_seq, prev_hash y entry_hash son el gancho para el
-- encadenamiento por hash que hará verificable la inmutabilidad frente a una
-- edición hecha por fuera de la aplicación; se llenan al firmar (tarea T3.9),
-- igual que 0001 dejó previstos los de la bitácora de auditoría.

CREATE TABLE clinical_records (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Toda atención pertenece a un paciente.
    patient_id         INTEGER NOT NULL REFERENCES patients (id),
    -- Una fila es una atención o una nota aclaratoria de otra atención.
    kind               TEXT    NOT NULL CHECK (kind IN ('encounter', 'correction')),
    -- Profesional responsable de lo que este registro documenta.
    professional_id    INTEGER NOT NULL REFERENCES users (id),
    -- Cuerpo clínico de la atención. Es lo único editable mientras es borrador.
    content            TEXT    NOT NULL DEFAULT '',
    -- Registro que esta corrección enmienda. Nulo en una atención.
    corrects_record_id INTEGER REFERENCES clinical_records (id),
    -- Estructura obligatoria de la corrección: qué decía / qué debía decir / motivo.
    previous_text      TEXT    NOT NULL DEFAULT '',
    corrected_text     TEXT    NOT NULL DEFAULT '',
    reason             TEXT    NOT NULL DEFAULT '',
    -- Autoría y sello temporal del borrador.
    created_by         INTEGER NOT NULL REFERENCES users (id),
    created_at         TEXT    NOT NULL,
    updated_at         TEXT    NOT NULL,
    -- Cierre. signed_at NULL significa que todavía es borrador.
    signed_by          INTEGER REFERENCES users (id),
    signed_at          TEXT,
    -- Encadenamiento por hash, asignado al firmar.
    chain_seq          INTEGER UNIQUE,
    prev_hash          TEXT,
    entry_hash         TEXT,
    -- Una corrección sin original, o sin los tres campos de estructura, no entra.
    CHECK (kind <> 'correction' OR (
        corrects_record_id IS NOT NULL
        AND previous_text <> ''
        AND corrected_text <> ''
        AND reason <> ''
    )),
    -- Una atención no puede declararse corrección de otra.
    CHECK (kind <> 'encounter' OR corrects_record_id IS NULL),
    -- El cierre se sella completo o no se sella: nunca a medias.
    CHECK (
        (signed_at IS NULL AND signed_by IS NULL AND chain_seq IS NULL AND entry_hash IS NULL)
        OR (signed_at IS NOT NULL AND signed_by IS NOT NULL AND chain_seq IS NOT NULL AND entry_hash IS NOT NULL)
    )
);

-- La línea de tiempo de un paciente se lee por paciente, en orden de alta.
CREATE INDEX idx_clinical_records_patient ON clinical_records (patient_id, id);

-- Encontrar las aclaraciones de un registro (para mostrarlas junto al original).
CREATE INDEX idx_clinical_records_corrects ON clinical_records (corrects_record_id);
