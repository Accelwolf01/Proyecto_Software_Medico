-- ============================================================================
-- ClinDesk - Sistema de Consultorios
-- Esquema fisico consolidado de la base de datos SQLite (version 1.0.0)
-- ----------------------------------------------------------------------------
-- Generado a partir de una base recien migrada con las 30 migraciones del
-- proyecto (migrations/0001..0030). Tablas: 44 | Vistas: 0
-- Columnas: 368 | Claves foraneas: 67
--
-- Uso:
--   sqlite3 consultorios.db < database/esquema.sql
--
-- El motor real es SQLite (modernc.org/sqlite, Go puro). Este script es la
-- representacion fisica portable del modelo; la aplicacion crea y actualiza la
-- base con su propio motor de migraciones al arrancar.
-- ============================================================================

PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;

-- Tabla: appointment_events
CREATE TABLE appointment_events (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    appointment_id     INTEGER NOT NULL REFERENCES appointments (id),
    kind               TEXT    NOT NULL
                       CHECK (kind IN ('created', 'rescheduled', 'cancelled', 'no_show', 'arrived', 'completed')),
    actor_id           INTEGER NOT NULL REFERENCES users (id),
    -- Sello del servidor, en UTC. Nunca proviene del cliente.
    occurred_at        TEXT    NOT NULL,
    reason_code        TEXT    NOT NULL DEFAULT '',
    reason_text        TEXT    NOT NULL DEFAULT '',
    previous_starts_at TEXT    NOT NULL DEFAULT '',
    new_starts_at      TEXT    NOT NULL DEFAULT '',
    previous_ends_at   TEXT    NOT NULL DEFAULT '',
    new_ends_at        TEXT    NOT NULL DEFAULT '',
    linked_record_id   INTEGER REFERENCES clinical_records (id)
);

-- Tabla: appointment_reasons
CREATE TABLE appointment_reasons (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    code     TEXT    NOT NULL,
    kind     TEXT    NOT NULL CHECK (kind IN ('cancel', 'no_show', 'reschedule')),
    label    TEXT    NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    active   INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    UNIQUE (kind, code)
);

-- Tabla: appointments
CREATE TABLE appointments (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    -- Profesional que atiende la cita. Es un usuario del sistema.
    professional_id  INTEGER NOT NULL REFERENCES users (id),
    -- Intervalo agendado, en UTC. Lo provee quien agenda, no el reloj del
    -- servidor; por eso no se compara con "ahora" al crear (se permite cargar
    -- citas pasadas para reconstruir la agenda).
    starts_at        TEXT    NOT NULL,
    ends_at          TEXT    NOT NULL,
    duration_minutes INTEGER NOT NULL CHECK (duration_minutes > 0),
    -- Caché del último evento. La historia completa vive en appointment_events.
    status           TEXT    NOT NULL DEFAULT 'scheduled'
                     CHECK (status IN ('scheduled', 'arrived', 'cancelled', 'no_show', 'completed')),
    notes            TEXT    NOT NULL DEFAULT '',
    -- Código libre de especialidad, a propósito sin clave foránea: desactivar
    -- una especialidad del catálogo no puede romper la historia de la agenda.
    specialty_code   TEXT    NOT NULL DEFAULT '',
    -- Atención que produjo la llegada del paciente. Nulo hasta que se enlaza.
    linked_record_id INTEGER REFERENCES clinical_records (id),
    created_by       INTEGER NOT NULL REFERENCES users (id),
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL,
    -- Una cita con fin anterior o igual al inicio no entra. Con los instantes
    -- normalizados a ancho fijo, la comparación de texto ordena como el tiempo.
    CHECK (ends_at > starts_at)
);

-- Tabla: audit_log
CREATE TABLE audit_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Marca de tiempo autoritativa del servidor, en UTC.
    occurred_at TEXT    NOT NULL,
    actor_id    INTEGER REFERENCES users (id),
    action      TEXT    NOT NULL,
    entity_type TEXT    NOT NULL,
    entity_id   TEXT,
    before_hash TEXT,
    after_hash  TEXT,
    details     TEXT,
    prev_hash   TEXT,
    entry_hash  TEXT
);

-- Tabla: availability_blocks
CREATE TABLE availability_blocks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Profesional que habilita la agenda. Es un usuario del sistema.
    professional_id INTEGER NOT NULL REFERENCES users (id),
    -- Ventana habilitada, en UTC. La provee el profesional, no el reloj del
    -- servidor; se permite habilitar días pasados para reconstruir la agenda.
    starts_at       TEXT    NOT NULL,
    ends_at         TEXT    NOT NULL,
    notes           TEXT    NOT NULL DEFAULT '',
    created_by      INTEGER NOT NULL REFERENCES users (id),
    created_at      TEXT    NOT NULL,
    -- Cierre del bloque. Nulo mientras la agenda siga habilitada.
    cancelled_by    INTEGER REFERENCES users (id),
    cancelled_at    TEXT    NOT NULL DEFAULT '',
    CHECK (ends_at > starts_at)
);

-- Tabla: clinical_records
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
    entry_hash         TEXT, archived_at TEXT, archived_by INTEGER REFERENCES users (id), archive_reason TEXT NOT NULL DEFAULT '',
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
    CHECK ((signed_at IS NULL) = (signed_by IS NULL)),
    -- Si hay huella de encadenamiento, hay posición y sello: nunca a medias.
    CHECK (entry_hash IS NULL OR (chain_seq IS NOT NULL AND signed_at IS NOT NULL))
);

-- Tabla: data_authorization_revocations
CREATE TABLE data_authorization_revocations (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    authorization_id INTEGER NOT NULL UNIQUE REFERENCES data_authorizations (id),
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    reason           TEXT    NOT NULL DEFAULT '',
    revoked_by       INTEGER NOT NULL,
    revoked_at       TEXT    NOT NULL
);

-- Tabla: data_authorizations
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

-- Tabla: dental_procedure
CREATE TABLE dental_procedure (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Clave estable que viaja en los hallazgos y plantillas.
    code              TEXT    NOT NULL UNIQUE,
    label             TEXT    NOT NULL,
    description       TEXT    NOT NULL DEFAULT '',
    -- Superficies aplicables: JSON array de claves del catálogo tooth_surface.
    -- Ej: ["occlusal", "mesial"] o [] para "todas". Se valida contra tooth_surface
    -- al escribir un hallazgo.
    applicable_surfaces TEXT    NOT NULL DEFAULT '[]',
    position          INTEGER NOT NULL DEFAULT 0,
    enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at        TEXT    NOT NULL,
    updated_at        TEXT    NOT NULL,
    CHECK (length(trim(code)) > 0),
    CHECK (length(trim(label)) > 0)
);

-- Tabla: dental_procedure_template
CREATE TABLE dental_procedure_template (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    specialty_code   TEXT    NOT NULL UNIQUE REFERENCES specialties (code),
    name             TEXT    NOT NULL,
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL,
    CHECK (length(trim(name)) > 0)
);

-- Tabla: dental_procedure_template_item
CREATE TABLE dental_procedure_template_item (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id     INTEGER NOT NULL REFERENCES dental_procedure_template (id),
    procedure_code  TEXT    NOT NULL REFERENCES dental_procedure (code),
    position        INTEGER NOT NULL DEFAULT 0,
    required        INTEGER NOT NULL DEFAULT 0 CHECK (required IN (0, 1)),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    UNIQUE (template_id, procedure_code)
);

-- Tabla: document_template_versions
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

-- Tabla: document_templates
CREATE TABLE document_templates (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    type_code  TEXT    NOT NULL UNIQUE REFERENCES document_types (code),
    name       TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    CHECK (length(trim(name)) > 0)
);

-- Tabla: document_types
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

-- Tabla: encounter_template_fields
CREATE TABLE encounter_template_fields (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id INTEGER NOT NULL REFERENCES encounter_templates (id),
    key         TEXT    NOT NULL,
    label       TEXT    NOT NULL,
    field_type  TEXT    NOT NULL DEFAULT 'text'
                CHECK (field_type IN ('text', 'textarea', 'number', 'date', 'select')),
    -- Opciones de la sección select, en JSON. Vacío para los demás tipos.
    options     TEXT    NOT NULL DEFAULT '[]',
    position    INTEGER NOT NULL DEFAULT 0,
    required    INTEGER NOT NULL DEFAULT 0 CHECK (required IN (0, 1)),
    UNIQUE (template_id, key)
);

-- Tabla: encounter_templates
CREATE TABLE encounter_templates (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    specialty_code TEXT    NOT NULL UNIQUE REFERENCES specialties (code),
    name           TEXT    NOT NULL,
    enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);

-- Tabla: field_defs
CREATE TABLE field_defs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    key         TEXT    NOT NULL UNIQUE,
    label       TEXT    NOT NULL,
    field_type  TEXT    NOT NULL DEFAULT 'text'
                CHECK (field_type IN ('text', 'textarea', 'number', 'date', 'select', 'phone', 'email')),
    -- Opciones del campo select, en JSON. Vacío para los demás tipos.
    options     TEXT    NOT NULL DEFAULT '[]',
    -- Orden de presentación en la ficha.
    position    INTEGER NOT NULL DEFAULT 0,
    required    INTEGER NOT NULL DEFAULT 0 CHECK (required IN (0, 1)),
    -- Un campo deshabilitado deja de ofrecerse y conserva los valores cargados.
    disabled_at TEXT,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

-- Tabla: history_deliveries
CREATE TABLE history_deliveries (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id             INTEGER NOT NULL REFERENCES patients (id),
    -- Identidad del paciente congelada al entregar la copia.
    patient_name           TEXT    NOT NULL,
    patient_document       TEXT    NOT NULL DEFAULT '',
    -- Alcance: toda la historia o un período concreto.
    scope                  TEXT    NOT NULL CHECK (scope IN ('total', 'parcial')),
    from_date              TEXT    NOT NULL DEFAULT '',
    to_date                TEXT    NOT NULL DEFAULT '',
    -- Qué contenía la copia. Una copia sin atenciones firmadas no se registra.
    record_count           INTEGER NOT NULL CHECK (record_count > 0),
    attachment_count       INTEGER NOT NULL CHECK (attachment_count >= 0),
    records_hash           TEXT    NOT NULL,
    -- Huella y tamaño del archivo ZIP entregado (PDF de la historia + adjuntos).
    content_sha256         TEXT    NOT NULL,
    content_size           INTEGER NOT NULL CHECK (content_size > 0),
    -- A quién se entregó y en qué calidad.
    recipient_name         TEXT    NOT NULL,
    recipient_document     TEXT    NOT NULL DEFAULT '',
    recipient_relationship TEXT    NOT NULL CHECK (recipient_relationship IN ('titular', 'representante')),
    medium                 TEXT    NOT NULL CHECK (medium IN ('electronico', 'impreso')),
    notes                  TEXT    NOT NULL DEFAULT '',
    delivered_by           INTEGER NOT NULL REFERENCES users (id),
    delivered_at           TEXT    NOT NULL, legal_basis TEXT NOT NULL DEFAULT '',
    CHECK (length(trim(patient_name)) > 0),
    CHECK (length(trim(recipient_name)) > 0),
    CHECK (length(records_hash) = 64),
    CHECK (length(content_sha256) = 64),
    -- Un alcance total no lleva fechas; uno parcial las exige y las ordena.
    CHECK (
        (scope = 'total' AND from_date = '' AND to_date = '') OR
        (scope = 'parcial' AND from_date <> '' AND to_date <> '' AND from_date <= to_date)
    )
);

-- Tabla: issued_documents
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

-- Tabla: patient_administrative_correction_changes
CREATE TABLE patient_administrative_correction_changes (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    correction_id INTEGER NOT NULL REFERENCES patient_administrative_corrections (id),
    -- Clave del dato corregido: una columna administrativa o la clave de un
    -- campo configurable del catálogo.
    field_key     TEXT    NOT NULL CHECK (field_key <> ''),
    field_label   TEXT    NOT NULL DEFAULT '',
    before_value  TEXT    NOT NULL DEFAULT '',
    after_value   TEXT    NOT NULL DEFAULT ''
);

-- Tabla: patient_administrative_corrections
CREATE TABLE patient_administrative_corrections (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id   INTEGER NOT NULL REFERENCES patients (id),
    -- Quién pidió la corrección: "titular", "representante", ...
    requested_by TEXT    NOT NULL CHECK (requested_by <> ''),
    -- El motivo o la solicitud tal como la formuló quien la pidió.
    reason       TEXT    NOT NULL CHECK (reason <> ''),
    -- Usuario que aplicó la corrección sobre la ficha.
    corrected_by INTEGER NOT NULL,
    created_at   TEXT    NOT NULL
);

-- Tabla: patient_allergies
CREATE TABLE patient_allergies (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    substance     TEXT    NOT NULL,
    reaction      TEXT    NOT NULL DEFAULT '',
    notes         TEXT    NOT NULL DEFAULT '',
    registered_by INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

-- Tabla: patient_allergy_resolutions
CREATE TABLE patient_allergy_resolutions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    allergy_id INTEGER NOT NULL UNIQUE REFERENCES patient_allergies (id),
    patient_id INTEGER NOT NULL REFERENCES patients (id),
    reason     TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT   NOT NULL
);

-- Tabla: patient_history
CREATE TABLE patient_history (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    category      TEXT    NOT NULL CHECK (category IN ('personal', 'familiar', 'quirurgico', 'medicacion')),
    description   TEXT    NOT NULL,
    detail        TEXT    NOT NULL DEFAULT '',
    registered_by INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

-- Tabla: patient_history_resolutions
CREATE TABLE patient_history_resolutions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    history_id  INTEGER NOT NULL UNIQUE REFERENCES patient_history (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

-- Tabla: patient_tooth
CREATE TABLE patient_tooth (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Toda fila pertenece a un paciente.
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    -- Notación FDI universal: cuadrante 1-4 + diente dentro del cuadrante.
    tooth_code    TEXT    NOT NULL CHECK (tooth_code GLOB '[1-4][1-9]'),
    recorded_by   INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

-- Tabla: patient_tooth_resolution
CREATE TABLE patient_tooth_resolution (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    tooth_id    INTEGER NOT NULL UNIQUE REFERENCES patient_tooth (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

-- Tabla: patients
CREATE TABLE patients (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    full_name               TEXT    NOT NULL,
    document_type           TEXT    NOT NULL DEFAULT '',
    document_number         TEXT    NOT NULL DEFAULT '',
    -- Fecha de nacimiento en formato YYYY-MM-DD. Vacío si no se conoce.
    birth_date              TEXT    NOT NULL DEFAULT '',
    phone                   TEXT    NOT NULL DEFAULT '',
    address                 TEXT    NOT NULL DEFAULT '',
    email                   TEXT    NOT NULL DEFAULT '',
    emergency_contact_name  TEXT    NOT NULL DEFAULT '',
    emergency_contact_phone TEXT    NOT NULL DEFAULT '',
    -- Valores de los campos configurables, en JSON. Solo contiene claves que
    -- existen en field_defs.
    field_values            TEXT    NOT NULL DEFAULT '{}',
    -- Un paciente deshabilitado conserva su fila; deja de ofrecerse.
    disabled_at             TEXT,
    created_at              TEXT    NOT NULL,
    updated_at              TEXT    NOT NULL
, deceased_at TEXT, deceased_reason TEXT NOT NULL DEFAULT '', deceased_recorded_by INTEGER REFERENCES users(id), deceased_recorded_at TEXT);

-- Tabla: privacy_notice_deliveries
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

-- Tabla: record_attachments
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
, issued_document_id INTEGER REFERENCES issued_documents (id));

-- Tabla: role_permissions
CREATE TABLE role_permissions (
    role_id    INTEGER NOT NULL REFERENCES roles (id),
    permission TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    PRIMARY KEY (role_id, permission)
);

-- Tabla: roles
CREATE TABLE roles (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT    NOT NULL UNIQUE,
    description TEXT    NOT NULL DEFAULT '',
    -- Un rol de sistema (por ejemplo, el de superadministrador) no se elimina
    -- nunca; se deshabilita.
    is_system   INTEGER NOT NULL DEFAULT 0 CHECK (is_system IN (0, 1)),
    disabled_at TEXT,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

-- Tabla: schema_migrations
CREATE TABLE schema_migrations (
	version    INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL,
	checksum   TEXT    NOT NULL,
	applied_at TEXT    NOT NULL
);

-- Tabla: sessions
CREATE TABLE sessions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Huella SHA-256 del testigo. El testigo en claro solo existe en la cookie
    -- del cliente y en el momento de entregarla.
    token_hash   TEXT    NOT NULL UNIQUE,
    user_id      INTEGER NOT NULL REFERENCES users (id),
    created_at   TEXT    NOT NULL,
    expires_at   TEXT    NOT NULL,
    last_seen_at TEXT    NOT NULL,
    closed_at    TEXT,
    remote_addr  TEXT    NOT NULL DEFAULT ''
, locked_at TEXT);

-- Tabla: specialties
CREATE TABLE specialties (
    code       TEXT    PRIMARY KEY,
    label      TEXT    NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    updated_at TEXT    NOT NULL
);

-- Tabla: system_config
CREATE TABLE system_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Tabla: third_party_authorization_revocations
CREATE TABLE third_party_authorization_revocations (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    authorization_id INTEGER NOT NULL UNIQUE REFERENCES third_party_authorizations (id),
    patient_id       INTEGER NOT NULL REFERENCES patients (id),
    reason           TEXT    NOT NULL DEFAULT '',
    revoked_by       INTEGER NOT NULL,
    revoked_at       TEXT    NOT NULL
);

-- Tabla: third_party_authorizations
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

-- Tabla: tooth_surface
CREATE TABLE tooth_surface (
    key    TEXT PRIMARY KEY NOT NULL,   -- identificador estable del catÃ¡logo
    label  TEXT NOT NULL                -- texto para mostrar; puede traducirse
);

-- Tabla: tooth_surface_finding
CREATE TABLE tooth_surface_finding (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    -- Una cara de un diente no puede tener dos hallazgos.
    tooth_id    INTEGER NOT NULL UNIQUE REFERENCES patient_tooth (id),
    surface_key TEXT    NOT NULL REFERENCES tooth_surface (key),
    description TEXT    NOT NULL,
    detail       TEXT    NOT NULL DEFAULT '',
    recorded_by  INTEGER NOT NULL,
    created_at   TEXT    NOT NULL
);

-- Tabla: tooth_surface_finding_resolution
CREATE TABLE tooth_surface_finding_resolution (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    finding_id  INTEGER NOT NULL UNIQUE REFERENCES tooth_surface_finding (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

-- Tabla: user_permission_overrides
CREATE TABLE user_permission_overrides (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER NOT NULL REFERENCES users (id),
    permission TEXT    NOT NULL,
    effect     TEXT    NOT NULL CHECK (effect IN ('allow', 'deny')),
    -- Quien otorgó o revocó la excepción. Queda registrado para poder responder
    -- quién concedió qué, además de la fila de auditoría.
    granted_by INTEGER REFERENCES users (id),
    created_at TEXT    NOT NULL,
    reason     TEXT    NOT NULL DEFAULT '',
    UNIQUE (user_id, permission)
);

-- Tabla: user_specialties
CREATE TABLE user_specialties (
    user_id        INTEGER NOT NULL REFERENCES users (id),
    specialty_code TEXT    NOT NULL REFERENCES specialties (code),
    created_at     TEXT    NOT NULL,
    PRIMARY KEY (user_id, specialty_code)
);

-- Tabla: users
CREATE TABLE users (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    username        TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    full_name       TEXT    NOT NULL,
    -- El usuario apunta a una fila de roles. Los permisos se resolverán en la
    -- fase de seguridad a partir del rol y de las excepciones por usuario; el
    -- código no compara nombres de rol.
    role_id         INTEGER REFERENCES roles (id),
    -- Bandera de superadministrador: posee implícitamente todos los permisos,
    -- incluidos los que se agreguen después.
    is_superadmin   INTEGER NOT NULL DEFAULT 0 CHECK (is_superadmin IN (0, 1)),
    -- Datos administrativos del documento de identidad. El tipo queda como
    -- texto a propósito: el catálogo de tipos vivirá en datos, no en el código.
    document_type   TEXT,
    document_number TEXT,
    password_hash   TEXT    NOT NULL,
    disabled_at     TEXT,
    created_at      TEXT    NOT NULL,
    updated_at      TEXT    NOT NULL
, pin_hash TEXT);

-- Indice: idx_appointment_events_appointment
CREATE INDEX idx_appointment_events_appointment ON appointment_events (appointment_id);

-- Indice: idx_appointment_reasons_kind
CREATE INDEX idx_appointment_reasons_kind ON appointment_reasons (kind, position);

-- Indice: idx_appointments_patient_starts
CREATE INDEX idx_appointments_patient_starts ON appointments (patient_id, starts_at);

-- Indice: idx_appointments_professional_starts
CREATE INDEX idx_appointments_professional_starts ON appointments (professional_id, starts_at);

-- Indice: idx_appointments_status
CREATE INDEX idx_appointments_status ON appointments (status);

-- Indice: idx_audit_log_actor
CREATE INDEX idx_audit_log_actor ON audit_log (actor_id);

-- Indice: idx_audit_log_entity
CREATE INDEX idx_audit_log_entity ON audit_log (entity_type, entity_id);

-- Indice: idx_audit_log_occurred_at
CREATE INDEX idx_audit_log_occurred_at ON audit_log (occurred_at);

-- Indice: idx_availability_open
CREATE INDEX idx_availability_open ON availability_blocks (professional_id, cancelled_at, starts_at);

-- Indice: idx_availability_professional_starts
CREATE INDEX idx_availability_professional_starts ON availability_blocks (professional_id, starts_at);

-- Indice: idx_clinical_records_archived
CREATE INDEX idx_clinical_records_archived ON clinical_records (patient_id, archived_at);

-- Indice: idx_clinical_records_corrects
CREATE INDEX idx_clinical_records_corrects ON clinical_records (corrects_record_id);

-- Indice: idx_clinical_records_patient
CREATE INDEX idx_clinical_records_patient ON clinical_records (patient_id, id);

-- Indice: idx_data_authorizations_patient
CREATE INDEX idx_data_authorizations_patient ON data_authorizations (patient_id);

-- Indice: idx_dental_procedure_position
CREATE INDEX idx_dental_procedure_position ON dental_procedure (position, id);

-- Indice: idx_dental_procedure_template_item_position
CREATE INDEX idx_dental_procedure_template_item_position
    ON dental_procedure_template_item (template_id, position);

-- Indice: idx_document_template_versions_template
CREATE INDEX idx_document_template_versions_template
    ON document_template_versions (template_id, version DESC);

-- Indice: idx_document_types_position
CREATE INDEX idx_document_types_position ON document_types (position, id);

-- Indice: idx_encounter_template_fields_position
CREATE INDEX idx_encounter_template_fields_position
    ON encounter_template_fields (template_id, position);

-- Indice: idx_field_defs_position
CREATE INDEX idx_field_defs_position ON field_defs (position);

-- Indice: idx_history_deliveries_delivered_at
CREATE INDEX idx_history_deliveries_delivered_at
    ON history_deliveries (delivered_at);

-- Indice: idx_history_deliveries_patient
CREATE INDEX idx_history_deliveries_patient
    ON history_deliveries (patient_id, delivered_at, id);

-- Indice: idx_issued_documents_patient
CREATE INDEX idx_issued_documents_patient ON issued_documents (patient_id, issued_at DESC);

-- Indice: idx_issued_documents_type
CREATE INDEX idx_issued_documents_type ON issued_documents (type_code, sequence DESC);

-- Indice: idx_patient_admin_correction_changes_correction
CREATE INDEX idx_patient_admin_correction_changes_correction ON patient_administrative_correction_changes (correction_id);

-- Indice: idx_patient_admin_corrections_patient
CREATE INDEX idx_patient_admin_corrections_patient ON patient_administrative_corrections (patient_id);

-- Indice: idx_patient_allergies_patient
CREATE INDEX idx_patient_allergies_patient ON patient_allergies (patient_id);

-- Indice: idx_patient_history_patient
CREATE INDEX idx_patient_history_patient ON patient_history (patient_id);

-- Indice: idx_patient_tooth_patient
CREATE INDEX idx_patient_tooth_patient ON patient_tooth (patient_id);

-- Indice: idx_patient_tooth_patient_code
CREATE UNIQUE INDEX idx_patient_tooth_patient_code ON patient_tooth (patient_id, tooth_code);

-- Indice: idx_patients_document_unique
CREATE UNIQUE INDEX idx_patients_document_unique
    ON patients (document_number)
    WHERE document_number <> '';

-- Indice: idx_patients_full_name
CREATE INDEX idx_patients_full_name ON patients (full_name);

-- Indice: idx_privacy_notice_deliveries_patient
CREATE INDEX idx_privacy_notice_deliveries_patient
    ON privacy_notice_deliveries (patient_id, delivered_at, id);

-- Indice: idx_privacy_notice_deliveries_version
CREATE INDEX idx_privacy_notice_deliveries_version
    ON privacy_notice_deliveries (template_version_id);

-- Indice: idx_record_attachments_document
CREATE UNIQUE INDEX idx_record_attachments_document
    ON record_attachments (issued_document_id)
    WHERE issued_document_id IS NOT NULL;

-- Indice: idx_record_attachments_record
CREATE INDEX idx_record_attachments_record ON record_attachments (record_id);

-- Indice: idx_role_permissions_permission
CREATE INDEX idx_role_permissions_permission ON role_permissions (permission);

-- Indice: idx_sessions_expires_at
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);

-- Indice: idx_sessions_user
CREATE INDEX idx_sessions_user ON sessions (user_id);

-- Indice: idx_third_party_authorizations_patient
CREATE INDEX idx_third_party_authorizations_patient ON third_party_authorizations (patient_id);

-- Indice: idx_tooth_surface_finding_patient
CREATE INDEX idx_tooth_surface_finding_patient ON tooth_surface_finding (patient_id);

-- Indice: idx_tooth_surface_finding_tooth
CREATE INDEX idx_tooth_surface_finding_tooth   ON tooth_surface_finding (tooth_id);

-- Indice: idx_user_permission_overrides_user
CREATE INDEX idx_user_permission_overrides_user ON user_permission_overrides (user_id);

-- Indice: idx_user_specialties_specialty
CREATE INDEX idx_user_specialties_specialty ON user_specialties (specialty_code);

-- Indice: idx_users_role
CREATE INDEX idx_users_role ON users (role_id);
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (1, 'base_schema', '2fca3074db28d9b15723f82ee22d627723a3a9d0a8bfd3fe4a0afa9f5022edf8', '2026-12-11T13:01:01.0765059Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (2, 'permissions', '40de7a34b16c61db438065b44054bb6617820e4ebff8cfdee27faa84cd1a0b46', '2026-12-11T13:01:01.0776783Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (3, 'sessions', '0de0fd085c7dd6705d19c743b2e6732fe442a1e68a78bb3a9df05d3bd07f0182', '2026-12-11T13:01:01.0776783Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (4, 'pin_and_session_lock', 'bbc31ce932bcfa1c4d3c016e2f188d177fd10060e4624a0456e3592af809081c', '2026-12-11T13:01:01.0776783Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (5, 'parameterization', 'b06f8ced27c3e017517d167247ecd81d8d1123e4f62233660c2ec4259e088038', '2026-12-11T13:01:01.0786844Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (6, 'patients', 'a1122411ce0c4861f3f6a6ca3236631b2a1b708d0fcc4b81b35b1e116001bfdf', '2026-12-11T13:01:01.0786844Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (7, 'patient_authorizations', 'a2e206755a0c2464ef6dba8b485aeee590a5399f1f5bf84f8a00760d5b3513a0', '2026-12-11T13:01:01.0796835Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (8, 'clinical_records', 'c014bcf6576f8ea12abde9410586a70ebd508d562c7797685423c7ac1a224419', '2026-12-11T13:01:01.0796835Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (9, 'clinical_immutability', 'cc2a28e6765eb758ca39a981a398afc7528d2bc978b76e835e280aef600118b3', '2026-12-11T13:01:01.0801911Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (10, 'clinical_no_replace', '61da749ccfc9e614a7dd22f080a504b853e7c8e017968fd2ff9316e5b82f59bb', '2026-12-11T13:01:01.0801911Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (11, 'patient_allergies', 'f706a5ea6dc4ec0ab2ac1a19199c084a7b734c5fc2eb972fc1927ca2b7d83660', '2026-12-11T13:01:01.0801911Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (12, 'patient_history', 'e30ef4878dfefc8983958c5b506a16d1505244d3f7c34a273593a6d5b930d149', '2026-12-11T13:01:01.0811938Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (13, 'record_attachments', '4c5352fea160ac2c5f87072bb37af8726600629da44db219e2314a724575c279', '2026-12-11T13:01:01.0811938Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (14, 'encounter_templates', '78f9b4f059992cdc4456d48e0e3415a5002a1297564d622f334719e5b5e1ea9e', '2026-12-11T13:01:01.0811938Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (15, 'patient_administrative_corrections', '29bf683347f5415eaf7ba1ae4cc513d3fefc75cd34c54f224d0c7ef81d39f51d', '2026-12-11T13:01:01.0821926Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (16, 'appointments', '9e7edfacfa540b66e7a8a24b647e4f5dec5cec1db065f77cc665e7a04ff26e0e', '2026-12-11T13:01:01.0821926Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (17, 'documents', '33937b4789c30a34702d803087ec5acd832c1d5fc5c32b482aa753c97c004179', '2026-12-11T13:01:01.0831926Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (18, 'issued_documents', '20ced9e5fbee8a82301614616e7179d1d5de2089330d6aa2a2c4f902a9e3637d', '2026-12-11T13:01:01.0831926Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (19, 'issued_document_attachments', 'ea8dafd1cd4d5063507d31b8c5e3b0177b90c1de64f362e339681647a1c7e294', '2026-12-11T13:01:01.0846972Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (20, 'availability_blocks', 'e76efc669469f1bbb4cc4e77e729f88a5c224be3a0410b7ffa338ecd393f2548', '2026-12-11T13:01:01.0846972Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (21, 'privacy_notice_deliveries', 'bb3e11a86b0a58faff51252a8a1c26da2ca1e44908643689cd3bb4a25e841809', '2026-12-11T13:01:01.0846972Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (22, 'history_deliveries', 'f9eb19275b8d5d3ac739986210bceeb3039adfada9141fee2b6ddb27ed868205', '2026-12-11T13:01:01.0846972Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (23, 'deceased_access', '5c7f6806453100fb690f08250c11cc569bf67d9eb124b8bee26b9b0aa904e80b', '2026-12-11T13:01:01.0897819Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (24, 'patient_tooth', '5440299e5e38c512f5c229420ecf90ac3a72b0ef1dd7874b94d1bad930eee3f3', '2026-12-11T13:01:01.0907823Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (25, 'dental_procedures', '1aae67cd3aecc895c3e38b9c3c960d87779ba7f7cc20c76d6e3549e72cf74846', '2026-12-11T13:01:01.092289Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (26, 'system_config', '752d3dc46a646f84208528ddc1275b11f19ea44ca191a0b23381df9a5bd3b6a3', '2026-12-11T13:01:01.092289Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (27, 'clinical_archive', '29f963ba1aa96b8582fb5902270b096a1a3252791a3c3b98df656a37f714ca19', '2026-12-11T13:01:01.0958025Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (28, 'user_specialties', '9337fd3328541c71ccf277121d96935c1eb0d1253069d80892fbc50f3d27028e', '2026-12-11T13:01:01.0958025Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (29, 'general_clinical_template', 'c708a444ae8dab6ac55c4019a7a8a14e8a0fa6220295038df9a9dc983f01dce6', '2026-12-11T13:01:01.0968022Z');
INSERT INTO "schema_migrations" ("version", "name", "checksum", "applied_at") VALUES (30, 'clinical_document_types', '4ffb25ce24881ce80b47489385e62b8b0404f4d597cf6e6ed9b9f46715a391a1', '2026-12-11T13:01:01.0968022Z');

COMMIT;
PRAGMA foreign_keys = ON;
