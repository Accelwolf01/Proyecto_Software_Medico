-- 0018_issued_documents.sql
--
-- Documentos emitidos: el artefacto congelado.
--
-- Principios que este esquema hace cumplir:
--   * Un documento emitido guarda su propio contenido ya resuelto, la versión de
--     plantilla con la que se emitió, su hash y el actor y el momento. Cambiar
--     la plantilla después no lo altera.
--   * La numeración es correlativa por tipo y no se reutiliza. El número visible
--     se arma con el prefijo del tipo y la secuencia, y es único.
--   * La tabla es append-only: un disparador rechaza UPDATE y DELETE. Un
--     documento emitido no se corrige ni se borra; si hace falta, se emite otro.
--   * El PDF se guarda en disco direccionado por su SHA-256 y su huella queda en
--     la fila, para poder comprobar que el archivo entregado es el emitido.
--   * El nombre y el documento del paciente se congelan como copia: una
--     corrección administrativa posterior no reescribe lo que se entregó.

CREATE TABLE issued_documents (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    type_code           TEXT    NOT NULL REFERENCES document_types (code),
    -- Paciente al que se emitió. Los tipos que no exigen paciente pueden
    -- emitirse sin uno.
    patient_id          INTEGER REFERENCES patients (id),
    -- Secuencia correlativa dentro del tipo, desde 1.
    sequence            INTEGER NOT NULL CHECK (sequence > 0),
    -- Número visible: prefijo del tipo y secuencia con seis dígitos.
    number              TEXT    NOT NULL UNIQUE,
    title               TEXT    NOT NULL,
    -- Cuerpo final, con los marcadores resueltos. Es el texto que se entregó.
    body                TEXT    NOT NULL,
    -- Copia congelada de la identidad del paciente al emitir.
    patient_name        TEXT    NOT NULL DEFAULT '',
    patient_document    TEXT    NOT NULL DEFAULT '',
    -- SHA-256 del contenido canónico congelado (tipo, número, título, cuerpo,
    -- paciente, versión e instante). Se recalcula en Go para verificar.
    content_hash        TEXT    NOT NULL,
    template_version_id INTEGER NOT NULL REFERENCES document_template_versions (id),
    template_version    INTEGER NOT NULL CHECK (template_version > 0),
    template_body_hash  TEXT    NOT NULL,
    -- Huella y tamaño del PDF entregado. El archivo vive bajo documents/.
    pdf_sha256          TEXT    NOT NULL,
    pdf_size            INTEGER NOT NULL CHECK (pdf_size > 0),
    issued_by           INTEGER NOT NULL REFERENCES users (id),
    issued_at           TEXT    NOT NULL,
    UNIQUE (type_code, sequence),
    CHECK (length(trim(title)) > 0),
    CHECK (length(trim(body)) > 0)
);

CREATE INDEX idx_issued_documents_patient ON issued_documents (patient_id, issued_at DESC);
CREATE INDEX idx_issued_documents_type ON issued_documents (type_code, sequence DESC);

CREATE TRIGGER trg_issued_documents_no_update
BEFORE UPDATE ON issued_documents
BEGIN
    SELECT RAISE(ABORT, 'un documento emitido no se modifica: emita uno nuevo');
END;

CREATE TRIGGER trg_issued_documents_no_delete
BEFORE DELETE ON issued_documents
BEGIN
    SELECT RAISE(ABORT, 'un documento emitido no se elimina: es la constancia de lo entregado');
END;
