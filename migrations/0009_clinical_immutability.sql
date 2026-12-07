-- 0009_clinical_immutability.sql
--
-- Inmutabilidad de la historia clínica, aplicada por la propia base.
--
-- Principios que este esquema hace cumplir:
--   * Un registro firmado no se modifica nunca más. El disparador rechaza
--     cualquier UPDATE sobre una fila con signed_at cargado, es decir, sobre un
--     registro ya cerrado. Un borrador (signed_at NULL) sigue siendo editable:
--     es el estado de trabajo previo a la firma, y el único UPDATE que la
--     historia admite es el que cierra el borrador.
--   * Un registro clínico no se elimina por ninguna vía, ni siquiera estando en
--     borrador. La retención legal es de quince años y no existe camino de
--     destrucción.
--
-- Lo anterior vale para la aplicación y también para una herramienta externa que
-- abra el archivo .db: el disparador vive en la base, no en el código. La
-- detección de una edición hecha por fuera de la aplicación que evada estos
-- disparadores (por ejemplo, reescribiendo el archivo) llega con el
-- encadenamiento por hash de T3.9.

-- El cierre es de ida: una vez sellado, el registro no se toca. El único UPDATE
-- permitido es el que va de borrador a firmado (OLD.signed_at IS NULL).
CREATE TRIGGER clinical_records_no_update_signed
BEFORE UPDATE ON clinical_records
WHEN OLD.signed_at IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'un registro clínico firmado no puede modificarse: agregue una nota aclaratoria');
END;

-- La historia no se destruye: no hay borrado, ni de un borrador.
CREATE TRIGGER clinical_records_no_delete
BEFORE DELETE ON clinical_records
BEGIN
    SELECT RAISE(ABORT, 'un registro clínico no puede eliminarse: la historia no se destruye');
END;
