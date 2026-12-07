-- 0028_user_specialties.sql
--
-- Qué especialidades ejerce cada cuenta: relación de muchos a muchos. Un
-- profesional puede atender varias especialidades y una especialidad la ejercen
-- varias cuentas.
--
-- Decisiones que este esquema hace explícitas:
--   * Una cuenta sin especialidades no es profesional. No se ofrece para agendar
--     ni para abrir la agenda; secretaría, por ejemplo, no tiene ninguna.
--   * Desactivar una especialidad no borra la relación. La fila conserva el
--     vínculo y la interfaz decide si la ofrece; así reactivarla no pierde el
--     trabajo de asignación.
--   * La relación es administrativa y mutable: se cambia cuando cambia el
--     equipo, y eso no toca la historia clínica.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE user_specialties (
    user_id        INTEGER NOT NULL REFERENCES users (id),
    specialty_code TEXT    NOT NULL REFERENCES specialties (code),
    created_at     TEXT    NOT NULL,
    PRIMARY KEY (user_id, specialty_code)
);

-- La consulta habitual es "quién atiende esta especialidad": la agenda filtra
-- por acá para ofrecer solo profesionales que la ejerzan.
CREATE INDEX idx_user_specialties_specialty ON user_specialties (specialty_code);
