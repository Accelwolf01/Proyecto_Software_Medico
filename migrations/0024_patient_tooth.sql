-- 0024_patient_tooth.sql
--
-- Odontograma del paciente: quÃ© dientes existen y el hallazgo clÃ­nico de cada
-- superficie. Sigue el patrÃ³n aditivo/inmutable de patient_history (migraciÃ³n
-- 0012): un diente o un hallazgo registrado no se edita ni se elimina; cuando
-- deja de ser vigente, la resoluciÃ³n vive en una tabla aparte, tambiÃ©n inmutable.
--
-- Principios que este esquema hace cumplir:
--   * NotaciÃ³n FDI universal (dos dÃ­gitos: cuadrante 1-4 + diente dentro del
--     cuadrante). Internacional y sin ambigÃ¼edad entre cuadrantes/dientes; la
--     validaciÃ³n exacta la hace el servidor en Go, esto es un backstop.
--   * Las superficies dentales son definiciones anatÃ³micas estables que viven en
--     datos (tooth_surface), no en cÃ³digo: agregar una superficie es una fila,
--     nunca una migraciÃ³n ni un cambio de compilaciÃ³n.
--   * Un hallazgo por superficie es Ãºnico: una cara de un diente no tiene dos.
--   * Las marcas de tiempo las sella el servidor en Go, en UTC.

CREATE TABLE tooth_surface (
    key    TEXT PRIMARY KEY NOT NULL,   -- identificador estable del catÃ¡logo
    label  TEXT NOT NULL                -- texto para mostrar; puede traducirse
);

INSERT INTO tooth_surface (key, label) VALUES
    ('occlusal', 'Oclusal / Incisal'),
    ('mesial',   'Mesial'),
    ('distal',   'Distal'),
    ('facial',   'Facial / Bucal'),
    ('lingual',  'Lingual / Palatinal');

CREATE TABLE patient_tooth (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Toda fila pertenece a un paciente.
    patient_id    INTEGER NOT NULL REFERENCES patients (id),
    -- Notación FDI universal: cuadrante 1-4 + diente dentro del cuadrante.
    tooth_code    TEXT    NOT NULL CHECK (tooth_code GLOB '[1-4][1-9]'),
    recorded_by   INTEGER NOT NULL,
    created_at    TEXT    NOT NULL
);

-- Un paciente no tiene el mismo diente registrado dos veces. Índice único sobre
-- (patient_id, tooth_code): defensa en profundidad junto con la verificación del
-- servicio; se usa un CREATE UNIQUE INDEX separado porque una restricción de tabla
-- entre columnas es sensible a la versión de SQLite del compilador.
CREATE UNIQUE INDEX idx_patient_tooth_patient_code ON patient_tooth (patient_id, tooth_code);

CREATE INDEX idx_patient_tooth_patient ON patient_tooth (patient_id);

CREATE TABLE tooth_surface_finding (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    -- Una cara de un diente no puede tener dos hallazgos.
    tooth_id    INTEGER NOT NULL UNIQUE REFERENCES patient_tooth (id),
    surface_key TEXT    NOT NULL REFERENCES tooth_surface (key),
    description TEXT    NOT NULL,
    detail       TEXT    NOT NULL DEFAULT '',
    recorded_by  INTEGER NOT NULL,
    created_at   TEXT    NOT NULL
);

CREATE INDEX idx_tooth_surface_finding_patient ON tooth_surface_finding (patient_id);
CREATE INDEX idx_tooth_surface_finding_tooth   ON tooth_surface_finding (tooth_id);

CREATE TABLE patient_tooth_resolution (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    tooth_id    INTEGER NOT NULL UNIQUE REFERENCES patient_tooth (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

CREATE TABLE tooth_surface_finding_resolution (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    finding_id  INTEGER NOT NULL UNIQUE REFERENCES tooth_surface_finding (id),
    patient_id  INTEGER NOT NULL REFERENCES patients (id),
    reason      TEXT    NOT NULL DEFAULT '',
    resolved_by INTEGER NOT NULL,
    resolved_at TEXT    NOT NULL
);

CREATE TRIGGER trg_patient_tooth_no_update
BEFORE UPDATE ON patient_tooth
BEGIN
    SELECT RAISE(ABORT, 'un diente registrado no puede modificarse: resuÃ©lvalo');
END;

CREATE TRIGGER trg_patient_tooth_no_delete
BEFORE DELETE ON patient_tooth
BEGIN
    SELECT RAISE(ABORT, 'un diente registrado no puede eliminarse: resuÃ©lvalo');
END;

CREATE TRIGGER trg_tooth_surface_finding_no_update
BEFORE UPDATE ON tooth_surface_finding
BEGIN
    SELECT RAISE(ABORT, 'un hallazgo registrado no puede modificarse: resuÃ©lvalo');
END;

CREATE TRIGGER trg_tooth_surface_finding_no_delete
BEFORE DELETE ON tooth_surface_finding
BEGIN
    SELECT RAISE(ABORT, 'un hallazgo registrado no puede eliminarse: resuÃ©lvalo');
END;

CREATE TRIGGER trg_patient_tooth_resolution_no_update
BEFORE UPDATE ON patient_tooth_resolution
BEGIN
    SELECT RAISE(ABORT, 'una resolucion de diente no puede modificarse');
END;

CREATE TRIGGER trg_patient_tooth_resolution_no_delete
BEFORE DELETE ON patient_tooth_resolution
BEGIN
    SELECT RAISE(ABORT, 'una resolucion de diente no puede eliminarse');
END;

CREATE TRIGGER trg_tooth_surface_finding_resolution_no_update
BEFORE UPDATE ON tooth_surface_finding_resolution
BEGIN
    SELECT RAISE(ABORT, 'una resolucion de hallazgo no puede modificarse');
END;

CREATE TRIGGER trg_tooth_surface_finding_resolution_no_delete
BEFORE DELETE ON tooth_surface_finding_resolution
BEGIN
    SELECT RAISE(ABORT, 'una resolucion de hallazgo no puede eliminarse');
END;

