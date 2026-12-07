-- 0017_documents.sql
--
-- Motor de documentos: catálogo de tipos y plantillas versionadas.
--
-- Principios que este esquema hace cumplir:
--   * El tipo de documento es una fila, no una constante del código. Agregar
--     "certificado médico" o "remisión" no requiere recompilar: es un tipo más,
--     con su nombre, su prefijo de numeración y si exige paciente. El código es
--     estable y no se puede cambiar: lo referencian las plantillas y, más
--     adelante, los documentos emitidos y su numeración.
--   * Una plantilla pertenece a un tipo y tiene versiones. Publicar una versión
--     nunca edita la anterior: se agrega la siguiente. Un documento emitido
--     queda atado para siempre a la versión con la que se emitió.
--   * Las versiones son append-only. Un disparador rechaza UPDATE y DELETE: la
--     versión que se usó para emitir no puede cambiar de texto después.
--   * Cada versión guarda el hash SHA-256 de su cuerpo. Permite comprobar que el
--     cuerpo leído es el que se publicó sin volver a calcular el encadenamiento.
--   * Los sellos de tiempo y el autor los pone el servidor; nunca el cliente.
--   * La numeración correlativa llega con la emisión. El prefijo vive en el tipo
--     para que el número se lea igual en pantalla y en el papel.

CREATE TABLE document_types (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Clave estable que viaja en las plantillas y en los documentos emitidos.
    code           TEXT    NOT NULL UNIQUE,
    name           TEXT    NOT NULL,
    -- Prefijo del número correlativo (REC, CON, AVP). Se guarda en mayúsculas.
    number_prefix  TEXT    NOT NULL,
    -- Si exige paciente, el documento no se puede emitir sin uno.
    requires_patient INTEGER NOT NULL DEFAULT 1 CHECK (requires_patient IN (0, 1)),
    position       INTEGER NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL,
    CHECK (length(trim(code)) > 0),
    CHECK (length(trim(name)) > 0),
    CHECK (length(trim(number_prefix)) > 0)
);

CREATE INDEX idx_document_types_position ON document_types (position, id);

-- Cambiar el código de un tipo rompería la relación con lo ya emitido. Se
-- renombra o se desactiva; no se reescribe su identidad.
CREATE TRIGGER trg_document_types_code_immutable
BEFORE UPDATE OF code ON document_types
BEGIN
    SELECT RAISE(ABORT, 'el código del tipo de documento no se cambia: cree otro tipo');
END;

-- Una plantilla por tipo. Las versiones viven en la tabla siguiente.
CREATE TABLE document_templates (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    type_code  TEXT    NOT NULL UNIQUE REFERENCES document_types (code),
    name       TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    CHECK (length(trim(name)) > 0)
);

-- Versiones de una plantilla. La versión 1 es la primera publicada; cada edición
-- crea la siguiente. El cuerpo es el texto que el consultorio decide; los
-- marcadores que se resuelven al emitir se definen en el servicio, no aquí.
CREATE TABLE document_template_versions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id  INTEGER NOT NULL REFERENCES document_templates (id),
    version      INTEGER NOT NULL CHECK (version > 0),
    title        TEXT    NOT NULL,
    body         TEXT    NOT NULL,
    -- SHA-256 del cuerpo, en hexadecimal. Se calcula en Go al publicar.
    body_hash    TEXT    NOT NULL,
    change_note  TEXT    NOT NULL DEFAULT '',
    published_by INTEGER NOT NULL REFERENCES users (id),
    published_at TEXT    NOT NULL,
    UNIQUE (template_id, version),
    CHECK (length(trim(title)) > 0),
    CHECK (length(trim(body)) > 0)
);

CREATE INDEX idx_document_template_versions_template
    ON document_template_versions (template_id, version DESC);

CREATE TRIGGER trg_document_template_versions_no_update
BEFORE UPDATE ON document_template_versions
BEGIN
    SELECT RAISE(ABORT, 'una versión de plantilla no se modifica: se publica la siguiente');
END;

CREATE TRIGGER trg_document_template_versions_no_delete
BEFORE DELETE ON document_template_versions
BEGIN
    SELECT RAISE(ABORT, 'una versión de plantilla no se elimina: el documento emitido la referencia');
END;

-- Tipos iniciales. El consultorio puede desactivarlos y agregar otros; el código
-- queda estable. Los tres exigen paciente.
INSERT INTO document_types (code, name, number_prefix, requires_patient, position, enabled, created_at, updated_at) VALUES
    ('prescription', 'Receta médica', 'REC', 1, 0, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z'),
    ('informed_consent', 'Consentimiento informado', 'CON', 1, 1, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z'),
    ('privacy_notice', 'Aviso de privacidad', 'AVP', 1, 2, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z');
