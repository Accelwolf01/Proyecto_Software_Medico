-- 0014_encounter_templates.sql
--
-- Estructura explícita de una atención como datos: cada especialidad define una
-- plantilla con sus secciones (motivo de consulta, hallazgos, diagnóstico, plan).
-- Agregar o quitar secciones no requiere cambiar código: es una fila más.
--
-- Principios que este esquema hace cumplir:
--   * Una plantilla por especialidad (v1), con sus secciones ordenadas.
--   * La sección vive en datos: clave estable, etiqueta, tipo y opciones, igual
--     que las definiciones de campos de la ficha del paciente.
--   * La plantilla describe cómo se compone una atención; no toca el formato del
--     registro clínico firmado, cuyo contenido sigue siendo un texto libre.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

-- Plantilla de atención por especialidad. La clave foránea ata la plantilla al
-- catálogo de especialidades: no hay plantilla sin especialidad.
CREATE TABLE encounter_templates (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    specialty_code TEXT    NOT NULL UNIQUE REFERENCES specialties (code),
    name           TEXT    NOT NULL,
    enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);

-- Secciones de una plantilla. La clave es estable dentro de la plantilla: es la
-- que identifica cada apartado de la atención. El orden de presentación lo fija
-- position.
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

CREATE INDEX idx_encounter_template_fields_position
    ON encounter_template_fields (template_id, position);

-- Una plantilla por especialidad y las cuatro secciones base, en orden. Activar
-- una especialidad y ofrecer una estructura de atención distinta es cuestión de
-- datos, no de código.
INSERT INTO encounter_templates (specialty_code, name, enabled, created_at, updated_at) VALUES
    ('medicine', 'Medicina general', 1, '2026-10-18T00:00:00Z', '2026-10-18T00:00:00Z'),
    ('dentistry', 'Odontología', 1, '2026-10-18T00:00:00Z', '2026-10-18T00:00:00Z');

INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required) VALUES
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'medicine'),
     'motivo_consulta', 'Motivo de consulta', 'textarea', '[]', 0, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'medicine'),
     'hallazgos', 'Hallazgos', 'textarea', '[]', 1, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'medicine'),
     'diagnostico', 'Diagnóstico', 'textarea', '[]', 2, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'medicine'),
     'plan', 'Plan', 'textarea', '[]', 3, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'dentistry'),
     'motivo_consulta', 'Motivo de consulta', 'textarea', '[]', 0, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'dentistry'),
     'hallazgos', 'Hallazgos', 'textarea', '[]', 1, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'dentistry'),
     'diagnostico', 'Diagnóstico', 'textarea', '[]', 2, 0),
    ((SELECT id FROM encounter_templates WHERE specialty_code = 'dentistry'),
     'plan', 'Plan', 'textarea', '[]', 3, 0);
