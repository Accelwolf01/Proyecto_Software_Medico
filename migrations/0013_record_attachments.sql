-- 0013_record_attachments.sql
--
-- Adjuntos de la atención: resultados de laboratorio, imágenes y fotografías
-- clínicas (Resolución 1995 de Colombia: parte de la historia clínica).
--
-- Un adjunto de la atención forma parte de la historia clínica: se guarda una
-- sola vez y es inmutable. El contenido vive en disco, direccionado por su
-- SHA-256; esta tabla conserva los metadatos y el vínculo con la atención y con
-- el paciente.
--
-- Principios:
--   * Un adjunto registrado no puede editarse ni eliminarse.
--   * El mismo contenido no se guarda dos veces: el archivo se reutiliza y cada
--     alta conserva su propia fila de metadatos.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE record_attachments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id   INTEGER NOT NULL REFERENCES clinical_records (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    filename    TEXT    NOT NULL,
    media_type  TEXT    NOT NULL,
    size_bytes  INTEGER NOT NULL,
    sha256      TEXT    NOT NULL,
    uploaded_by INTEGER NOT NULL,
    created_at  TEXT    NOT NULL
);

CREATE INDEX idx_record_attachments_record ON record_attachments (record_id);

CREATE TRIGGER trg_record_attachments_no_update
BEFORE UPDATE ON record_attachments
BEGIN
    SELECT RAISE(ABORT, 'un adjunto registrado no puede modificarse');
END;

CREATE TRIGGER trg_record_attachments_no_delete
BEFORE DELETE ON record_attachments
BEGIN
    SELECT RAISE(ABORT, 'un adjunto registrado no puede eliminarse');
END;
