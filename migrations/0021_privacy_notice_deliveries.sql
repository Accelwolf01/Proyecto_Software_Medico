-- 0021_privacy_notice_deliveries.sql
--
-- Constancia de entrega del aviso de privacidad (Ley 1581 de 2012, art. 12).
--
-- Principios que este esquema hace cumplir:
--   * El aviso de privacidad es un documento versionado. La constancia guarda
--     la versión que se entregó con su título, su cuerpo completo y la huella
--     del cuerpo. Así la prueba no depende de que la plantilla siga vigente.
--   * La constancia dice a quién se entregó, en qué calidad, por qué medio, quién
--     lo entregó y cuándo. El momento lo sella el servidor, nunca el cliente.
--   * La fila es append-only: una entrega no se corrige ni se borra. Si hubo un
--     error, se registra otra entrega y la anterior queda a la vista.
--   * El paciente y el usuario que entrega deben existir. La base lo exige con
--     claves foráneas, no solo el servicio.

CREATE TABLE privacy_notice_deliveries (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id             INTEGER NOT NULL REFERENCES patients (id),
    -- Versión de la plantilla que se entregó, y su contenido congelado.
    template_version_id    INTEGER NOT NULL REFERENCES document_template_versions (id),
    template_version       INTEGER NOT NULL CHECK (template_version > 0),
    title                  TEXT    NOT NULL,
    body                   TEXT    NOT NULL,
    body_hash              TEXT    NOT NULL,
    -- A quién se entregó y en qué calidad: el propio titular o su representante.
    recipient_name         TEXT    NOT NULL,
    recipient_document     TEXT    NOT NULL DEFAULT '',
    recipient_relationship TEXT    NOT NULL CHECK (recipient_relationship IN ('titular', 'representante')),
    -- El medio forma parte de la prueba, igual que en las autorizaciones.
    medium                 TEXT    NOT NULL CHECK (medium IN ('papel', 'digital_firmado', 'en_pantalla')),
    notes                  TEXT    NOT NULL DEFAULT '',
    delivered_by           INTEGER NOT NULL REFERENCES users (id),
    delivered_at           TEXT    NOT NULL,
    CHECK (length(trim(recipient_name)) > 0),
    CHECK (length(trim(title)) > 0),
    CHECK (length(trim(body)) > 0)
);

CREATE INDEX idx_privacy_notice_deliveries_patient
    ON privacy_notice_deliveries (patient_id, delivered_at, id);

CREATE INDEX idx_privacy_notice_deliveries_version
    ON privacy_notice_deliveries (template_version_id);

CREATE TRIGGER trg_privacy_notice_deliveries_no_update
BEFORE UPDATE ON privacy_notice_deliveries
BEGIN
    SELECT RAISE(ABORT, 'una constancia de entrega no se modifica: se registra otra entrega');
END;

CREATE TRIGGER trg_privacy_notice_deliveries_no_delete
BEFORE DELETE ON privacy_notice_deliveries
BEGIN
    SELECT RAISE(ABORT, 'una constancia de entrega no se elimina');
END;
