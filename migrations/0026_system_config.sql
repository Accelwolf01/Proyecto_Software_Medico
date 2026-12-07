-- 0026_system_config.sql
--
-- Tabla de configuración del sistema para valores globales como la
-- clave de máquina (T7.2) y futuros ajustes de instancia.

CREATE TABLE system_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- No se permite borrar ni modificar claves del sistema una vez creadas.
CREATE TRIGGER trg_system_config_no_delete
BEFORE DELETE ON system_config
BEGIN
    SELECT RAISE(ABORT, 'la configuracion del sistema no se elimina');
END;

CREATE TRIGGER trg_system_config_no_update_key
BEFORE UPDATE OF key ON system_config
BEGIN
    SELECT RAISE(ABORT, 'la clave de configuracion no se cambia');
END;