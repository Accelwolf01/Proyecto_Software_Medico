-- 0003_sessions.sql
--
-- Sesiones del lado del servidor, con expiración y cierre.
--
-- La sesión vive en la base, no en el cliente. La cookie del navegador solo
-- lleva un testigo opaco; el servidor guarda su huella (nunca el testigo en
-- claro) y decide si la sesión sigue vigente. Cerrar sesión marca closed_at en
-- lugar de borrar la fila, para conservar el rastro y poder auditar el acceso.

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
);

CREATE INDEX idx_sessions_user ON sessions (user_id);
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);
