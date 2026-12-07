-- 0004_pin_and_session_lock.sql
--
-- Bloqueo de sesión y cambio rápido de usuario con PIN, para puestos
-- compartidos.
--
-- En un consultorio pequeño el mismo equipo lo usan varias personas. Obligar a
-- escribir la contraseña completa cada vez que alguien se levanta de la silla no
-- protege nada: empuja a compartir la contraseña. El PIN resuelve el cambio
-- rápido sin volver a teclear la contraseña, y el bloqueo deja claro quién está
-- usando el equipo.
--
-- El PIN es una comodidad, no una credencial fuerte: se guarda con el mismo
-- argon2id que la contraseña y nunca en claro. La identidad sigue siendo la
-- cuenta de la persona: el PIN no autoriza nada por sí solo.
--
-- Las marcas de tiempo las sella el servidor en Go, en UTC.

-- PIN opcional de la persona. Nulo significa que no configuró ninguno y por
-- lo tanto no puede usar el cambio rápido.
ALTER TABLE users ADD COLUMN pin_hash TEXT;

-- Marca de tiempo del bloqueo de la sesión. Nula significa desbloqueada. La
-- sesión bloqueada no sirve para operar, solo para desbloquearse o cambiar de
-- usuario.
ALTER TABLE sessions ADD COLUMN locked_at TEXT;
