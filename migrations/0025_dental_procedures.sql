-- 0025_dental_procedures.sql
--
-- Catálogo de procedimientos odontológicos y plantilla por especialidad.
-- Los procedimientos viven en datos (principio 4): agregar "endodoncia",
-- "corona", "sellante" no requiere recompilar.
--
-- Principios que este esquema hace cumplir:
--   * Un procedimiento es una fila con código estable, etiqueta, descripción
--     y qué superficies del catálogo tooth_surface le son aplicables.
--   * Cada especialidad tiene su plantilla de procedimientos ofrecidos.
--   * El procedimiento ejecutado se registra en tooth_surface_finding
--     (description = código de procedimiento, detail = notas), reutilizando
--     la tabla ya existente y su inmutabilidad/resolución.

-- Catálogo de procedimientos odontológicos.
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

CREATE INDEX idx_dental_procedure_position ON dental_procedure (position, id);

-- El código no cambia: lo referencian hallazgos y plantillas.
CREATE TRIGGER trg_dental_procedure_code_immutable
BEFORE UPDATE OF code ON dental_procedure
BEGIN
    SELECT RAISE(ABORT, 'el codigo del procedimiento no se cambia: cree otro');
END;

-- Plantilla de procedimientos por especialidad.
-- Qué procedimientos ofrece cada especialidad y en qué orden.
CREATE TABLE dental_procedure_template (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    specialty_code   TEXT    NOT NULL UNIQUE REFERENCES specialties (code),
    name             TEXT    NOT NULL,
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL,
    CHECK (length(trim(name)) > 0)
);

-- Procedimientos de la plantilla de una especialidad.
CREATE TABLE dental_procedure_template_item (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id     INTEGER NOT NULL REFERENCES dental_procedure_template (id),
    procedure_code  TEXT    NOT NULL REFERENCES dental_procedure (code),
    position        INTEGER NOT NULL DEFAULT 0,
    required        INTEGER NOT NULL DEFAULT 0 CHECK (required IN (0, 1)),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    UNIQUE (template_id, procedure_code)
);

CREATE INDEX idx_dental_procedure_template_item_position
    ON dental_procedure_template_item (template_id, position);

-- Procedimientos canónicos iniciales. El consultorio los desactiva/agrega por datos.
-- Superficies aplicables expresadas en JSON para validación en Go (principio 4).
INSERT INTO dental_procedure (code, label, description, applicable_surfaces, position, enabled, created_at, updated_at) VALUES
    ('filling', 'Restauración (empaste)', 'Restauración directa con composite/amalgama',
     '["occlusal", "mesial", "distal", "facial", "lingual"]', 0, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('crown', 'Corona', 'Corona total (metal-cerámica, zirconia, etc.)',
     '["occlusal", "mesial", "distal", "facial", "lingual"]', 1, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('endodontics', 'Endodoncia', 'Tratamiento de conductos (uni/bimultirradicular)',
     '[]', 2, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('extraction', 'Exodoncia', 'Extracción simple o quirúrgica',
     '[]', 3, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('sealant', 'Sellante de fosas y fisuras', 'Sellante preventivo en superficie oclusal',
     '["occlusal"]', 4, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('prophylaxis', 'Profilaxis (limpieza)', 'Limpieza dental profesional',
     '[]', 5, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('fluoride', 'Aplicación de flúor', 'Barniz/gel de flúor tópico',
     '[]', 6, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z'),
    ('splint', 'Férula/aponador', 'Férula de descarga o aparato ortopédico',
     '[]', 7, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');

-- Plantilla para odontología (specialty_code = 'dentistry').
INSERT INTO dental_procedure_template (specialty_code, name, enabled, created_at, updated_at) VALUES
    ('dentistry', 'Odontología general', 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');

-- Items de la plantilla: todos los procedimientos canónicos, en orden.
INSERT INTO dental_procedure_template_item (template_id, procedure_code, position, required, enabled) VALUES
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'filling', 0, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'crown', 1, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'endodontics', 2, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'extraction', 3, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'sealant', 4, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'prophylaxis', 5, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'fluoride', 6, 0, 1),
    ((SELECT id FROM dental_procedure_template WHERE specialty_code = 'dentistry'), 'splint', 7, 0, 1);