-- 0007_patient_authorizations.sql
--
-- Autorizaciones del titular sobre sus datos personales (Ley 1581 de Colombia) y
-- autorizaciones de acceso de terceros.
--
-- Principios que este esquema hace cumplir:
--   * La autorización es prueba legal. Una vez registrada es inmutable: no puede
--     editarse ni eliminarse. Se conserva la versión exacta del texto aceptado,
--     su hash, el medio de captura y quién y cuándo la registró.
--   * Revocar no borra. La revocación vive en una tabla aparte, también
--     inmutable, de modo que el registro original y el momento de la revocación
--     quedan ambos probados.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

-- Autorizaciones de tratamiento de datos personales.
CREATE TABLE data_authorizations (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    -- Versión exacta del texto aceptado, para poder reconstruir qué se aceptó.
    policy_version   TEXT    NOT NULL,
    policy_text      TEXT    NOT NULL,
    -- Hash del texto aceptado: permite probar que el texto no cambió.
    policy_text_hash TEXT    NOT NULL,
    -- Medio de captura: cómo se obtuvo la aceptación.
    medium           TEXT    NOT NULL
                     CHECK (medium IN ('papel', 'digital_firmado', 'en_pantalla')),
    -- Fecha en que el titular aceptó, en formato YYYY-MM-DD. Vacío si se desconoce.
    accepted_on      TEXT    NOT NULL DEFAULT '',
    -- Usuario que capturó la autorización.
    registered_by    INTEGER NOT NULL,
    -- Sello del servidor.
    created_at       TEXT    NOT NULL
);

CREATE INDEX idx_data_authorizations_patient ON data_authorizations (patient_id);

CREATE TRIGGER trg_data_authorizations_no_update
BEFORE UPDATE ON data_authorizations
BEGIN
    SELECT RAISE(ABORT, 'una autorización registrada no puede modificarse: revóquela');
END;

CREATE TRIGGER trg_data_authorizations_no_delete
BEFORE DELETE ON data_authorizations
BEGIN
    SELECT RAISE(ABORT, 'una autorización registrada no puede eliminarse: revóquela');
END;

-- Revocaciones. Tabla solo de inserción: la fila de la autorización nunca se toca.
CREATE TABLE data_authorization_revocations (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    authorization_id INTEGER NOT NULL UNIQUE REFERENCES data_authorizations (id),
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    reason           TEXT    NOT NULL DEFAULT '',
    revoked_by       INTEGER NOT NULL,
    revoked_at       TEXT    NOT NULL
);

CREATE TRIGGER trg_data_authorization_revocations_no_update
BEFORE UPDATE ON data_authorization_revocations
BEGIN
    SELECT RAISE(ABORT, 'una revocación registrada no puede modificarse');
END;

CREATE TRIGGER trg_data_authorization_revocations_no_delete
BEFORE DELETE ON data_authorization_revocations
BEGIN
    SELECT RAISE(ABORT, 'una revocación registrada no puede eliminarse');
END;

-- Autorizaciones de acceso de terceros otorgadas por el titular.
CREATE TABLE third_party_authorizations (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id          INTEGER NOT NULL REFERENCES patients (id),
    third_party_name    TEXT    NOT NULL,
    third_party_document TEXT   NOT NULL DEFAULT '',
    relationship        TEXT    NOT NULL DEFAULT '',
    -- Alcance de lo autorizado.
    scope               TEXT    NOT NULL DEFAULT '',
    policy_version      TEXT    NOT NULL,
    policy_text         TEXT    NOT NULL,
    policy_text_hash    TEXT    NOT NULL,
    medium              TEXT    NOT NULL
                        CHECK (medium IN ('papel', 'digital_firmado', 'en_pantalla')),
    accepted_on         TEXT    NOT NULL DEFAULT '',
    registered_by       INTEGER NOT NULL,
    created_at          TEXT    NOT NULL
);

CREATE INDEX idx_third_party_authorizations_patient ON third_party_authorizations (patient_id);

CREATE TRIGGER trg_third_party_authorizations_no_update
BEFORE UPDATE ON third_party_authorizations
BEGIN
    SELECT RAISE(ABORT, 'una autorización de terceros no puede modificarse: revóquela');
END;

CREATE TRIGGER trg_third_party_authorizations_no_delete
BEFORE DELETE ON third_party_authorizations
BEGIN
    SELECT RAISE(ABORT, 'una autorización de terceros no puede eliminarse: revóquela');
END;

CREATE TABLE third_party_authorization_revocations (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    authorization_id INTEGER NOT NULL UNIQUE REFERENCES third_party_authorizations (id),
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    reason           TEXT    NOT NULL DEFAULT '',
    revoked_by       INTEGER NOT NULL,
    revoked_at       TEXT    NOT NULL
);

CREATE TRIGGER trg_third_party_authorization_revocations_no_update
BEFORE UPDATE ON third_party_authorization_revocations
BEGIN
    SELECT RAISE(ABORT, 'una revocación registrada no puede modificarse');
END;

CREATE TRIGGER trg_third_party_authorization_revocations_no_delete
BEFORE DELETE ON third_party_authorization_revocations
BEGIN
    SELECT RAISE(ABORT, 'una revocación registrada no puede eliminarse');
END;
