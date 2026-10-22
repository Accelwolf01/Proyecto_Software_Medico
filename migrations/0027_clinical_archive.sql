-- 0027_clinical_archive.sql
--
-- Archivo central de la historia clínica (T8.9).
--
-- Principios:
--   * La ley exige retención de 15 años; la historia NUNCA se borra.
--   * Cuando una historia sale de la ventana de gestión (paciente sin atención
--     por N años), se "archiva": pasa a estado archivado pero sigue completa.
--   * El archivo central es consultable y recuperable en un clic cuando el
--     paciente vuelve. No es un respaldo, es parte de la base viva.
--   * El archivado es un evento auditable: quién, cuándo y por qué.
--   * Solo se archivan atenciones firmadas (no borradores).

ALTER TABLE clinical_records ADD COLUMN archived_at TEXT;
ALTER TABLE clinical_records ADD COLUMN archived_by INTEGER REFERENCES users (id);
ALTER TABLE clinical_records ADD COLUMN archive_reason TEXT NOT NULL DEFAULT '';

-- Índice para listar registros archivados por paciente.
CREATE INDEX idx_clinical_records_archived ON clinical_records (patient_id, archived_at);

-- Disparador: solo se puede archivar un registro firmado.
CREATE TRIGGER clinical_records_archive_only_signed
BEFORE UPDATE ON clinical_records
WHEN NEW.archived_at IS NOT NULL AND OLD.archived_at IS NULL
BEGIN
    SELECT CASE
        WHEN OLD.signed_at IS NULL THEN
            RAISE(ABORT, 'solo se puede archivar un registro firmado (no borrador)')
    END;
END;

-- Disparador: una vez archivado, no se desarchiva desde la aplicación
-- (la recuperación se hace creando una NUEVA atención vinculada, no
-- modificando el registro archivado). Si se necesita desarchivar por
-- error, es operación de admin con presencia física + rescate.
CREATE TRIGGER clinical_records_no_unarchive
BEFORE UPDATE ON clinical_records
WHEN OLD.archived_at IS NOT NULL AND NEW.archived_at IS NULL
BEGIN
    SELECT RAISE(ABORT, 'un registro archivado no se desarchiva: cree una nueva atención si el paciente vuelve');
END;