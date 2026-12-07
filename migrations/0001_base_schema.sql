-- 0001_base_schema.sql
--
-- Esquema base del sistema de consultorios: usuarios, roles y bitácora de
-- auditoría.
--
-- Principios que este esquema hace cumplir:
--   * Las definiciones viven en datos. Los roles son filas y los nombres de
--     ellos nunca se comparan en el código.
--   * Deshabilitar, nunca eliminar. Todas las entidades con historia tienen una
--     columna disabled_at en lugar de un camino de borrado.
--   * Las marcas de tiempo las sella el servidor. No se usan DEFAULT de fecha en
--     la base: quien escribe es el servidor en Go, en UTC.
--
-- Los identificadores llevan AUTOINCREMENT para que un rowid no se reutilice
-- después de una baja, lo que importa sobre todo en la bitácora de auditoría.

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
);

CREATE INDEX idx_users_role ON users (role_id);

-- Bitácora de auditoría: solo se agregan filas. También se auditan las lecturas,
-- por lo que esta tabla crece más rápido que las demás. Los campos prev_hash y
-- entry_hash son el gancho para el encadenamiento por hash que hará verificable
-- la inmutabilidad frente a una edición hecha por fuera de la aplicación.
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

CREATE INDEX idx_audit_log_occurred_at ON audit_log (occurred_at);
CREATE INDEX idx_audit_log_entity ON audit_log (entity_type, entity_id);
CREATE INDEX idx_audit_log_actor ON audit_log (actor_id);

-- Inmutabilidad de la bitácora, aplicada por la propia base: ni la aplicación ni
-- un administrador pueden modificar ni borrar una fila. Nadie queda por encima
-- del registro, porque las acciones del administrador son las que más importan.
-- La inmutabilidad *verificable* frente a una edición hecha por fuera de la
-- aplicación (con otra herramienta sobre el archivo .db) se completa con el
-- encadenamiento por hash de la fase de historia clínica.
CREATE TRIGGER audit_log_no_update
BEFORE UPDATE ON audit_log
BEGIN
    SELECT RAISE(ABORT, 'la bitácora de auditoría solo admite inserciones: no se puede modificar');
END;

CREATE TRIGGER audit_log_no_delete
BEFORE DELETE ON audit_log
BEGIN
    SELECT RAISE(ABORT, 'la bitácora de auditoría solo admite inserciones: no se puede borrar');
END;
