-- 0010_clinical_no_replace.sql
--
-- Cierra la vía de reemplazo de la historia clínica.
--
-- INSERT OR REPLACE no dispara el rechazo de borrado por defecto: SQLite
-- resuelve el conflicto eliminando la fila que colisiona, y los disparadores
-- DELETE solo se ejecutan si recursive_triggers está activo. Sin esta guarda,
-- un INSERT OR REPLACE podía destruir un registro firmado sin pasar por el
-- disparador clinical_records_no_delete.
--
-- La guarda corre BEFORE INSERT y ve la fila anterior antes de que SQLite la
-- elimine. Rechaza cualquier alta que reutilice un id o un chain_seq ya
-- existente: la historia solo crece, no se reemplaza.
--
-- La detección de una reescritura hecha por fuera de la aplicación, que evada
-- también estos disparadores, llega con el encadenamiento por hash de T3.9.

CREATE TRIGGER clinical_records_no_replace
BEFORE INSERT ON clinical_records
WHEN EXISTS (SELECT 1 FROM clinical_records WHERE id = NEW.id)
  OR (NEW.chain_seq IS NOT NULL AND EXISTS (
        SELECT 1 FROM clinical_records WHERE chain_seq = NEW.chain_seq))
BEGIN
    SELECT RAISE(ABORT, 'un registro clínico no puede reemplazarse: agregue una nota aclaratoria');
END;
