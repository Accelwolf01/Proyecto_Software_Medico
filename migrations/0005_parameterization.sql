-- 0005_parameterization.sql
--
-- Parametrización del consultorio: definiciones de campos de la ficha del
-- paciente y activación de especialidades.
--
-- Principios que este esquema hace cumplir:
--   * Las definiciones viven en datos, no en código. Agregar un campo
--     administrativo al paciente no requiere una migración de esquema.
--   * Deshabilitar, nunca eliminar. Un campo deshabilitado deja de ofrecerse
--     pero conserva su definición, de modo que los valores ya cargados en las
--     fichas de los pacientes no se pierden.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

-- Catálogo de campos configurables de la ficha administrativa del paciente. La
-- clave es estable: es la que viaja como llave dentro de la columna JSON de
-- valores del paciente.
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

CREATE INDEX idx_field_defs_position ON field_defs (position);

-- Activación de especialidad por instalación. Las filas viven en datos para que
-- activar odontología no sea un cambio de código. El consultorio puede habilitar
-- una, otra o ambas.
CREATE TABLE specialties (
    code       TEXT    PRIMARY KEY,
    label      TEXT    NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    updated_at TEXT    NOT NULL
);

INSERT INTO specialties (code, label, enabled, updated_at) VALUES
    ('medicine', 'Medicina general', 1, '2026-10-17T00:00:00Z'),
    ('dentistry', 'Odontología', 0, '2026-10-17T00:00:00Z');
