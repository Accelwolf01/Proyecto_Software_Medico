-- 0020_availability_blocks.sql
--
-- Disponibilidad del profesional.
--
-- Principios que este esquema hace cumplir:
--   * La agenda se habilita primero. Un bloque es una ventana concreta en la
--     que el profesional atiende; una cita solo puede ocupar un intervalo
--     cubierto por un bloque abierto. Sin bloque no hay cita.
--   * El bloque es concreto, no una plantilla semanal: el profesional puede
--     habilitar el martes de 09:00 a 13:00 y no habilitar el miércoles. Si un
--     día no viene, no abre ese bloque o cierra el que ya había abierto.
--   * Cerrar un bloque no borra: se marca con cancelled_at y cancelled_by. Un
--     bloque con citas vivas no se puede cerrar, porque dejaría citas fuera de
--     la agenda habilitada; primero se reprograman o se cancelan.
--   * Los instantes se guardan en UTC, al segundo y en RFC3339 con ancho fijo,
--     igual que las citas. Así la comparación lexicográfica ordena como el
--     tiempo y el solapamiento se resuelve como un intervalo más.
--   * Las marcas de creación y cierre las sella el servidor en Go. Nunca se
--     acepta un "ahora" provisto por el cliente.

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

-- La agenda se lee por profesional y por ventana; los bloques abiertos son los
-- únicos que habilitan citas.
CREATE INDEX idx_availability_professional_starts ON availability_blocks (professional_id, starts_at);
CREATE INDEX idx_availability_open ON availability_blocks (professional_id, cancelled_at, starts_at);

CREATE TRIGGER trg_availability_no_delete
BEFORE DELETE ON availability_blocks
BEGIN
    SELECT RAISE(ABORT, 'un bloque de disponibilidad no se elimina: se cierra');
END;

CREATE TRIGGER trg_availability_no_update_window
BEFORE UPDATE OF professional_id, starts_at, ends_at ON availability_blocks
BEGIN
    SELECT RAISE(ABORT, 'la ventana de un bloque no se edita: se cierra y se abre otra');
END;
