-- 0002_permissions.sql
--
-- Modelo de permisos: composición de roles y excepciones individuales.
--
-- Principios que este esquema hace cumplir:
--   * Los roles son datos. Un permiso concedido a un rol es una fila, nunca una
--     comparación de nombres en el código.
--   * Un permiso puede venir del rol o de una excepción individual. La
--     denegación explícita gana sobre cualquier concesión.
--   * Las definiciones de los permisos viven en el registro que cada módulo
--     declara al arrancar; estas tablas solo guardan las concesiones.
--
-- Los permisos se guardan por su clave textual (por ejemplo "users.read") para
-- que un módulo agregado después no requiera una migración de esquema.

-- Permisos concedidos a un rol. La clave primaria compuesta evita duplicados.
CREATE TABLE role_permissions (
    role_id    INTEGER NOT NULL REFERENCES roles (id),
    permission TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    PRIMARY KEY (role_id, permission)
);

CREATE INDEX idx_role_permissions_permission ON role_permissions (permission);

-- Excepciones por usuario. Una fila por usuario y permiso: el efecto vigente se
-- actualiza en el lugar y el historial queda en la bitácora de auditoría, que es
-- append-only. El efecto solo admite permitir o denegar.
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

CREATE INDEX idx_user_permission_overrides_user ON user_permission_overrides (user_id);
