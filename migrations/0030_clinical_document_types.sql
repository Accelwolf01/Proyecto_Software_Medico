-- 0030_clinical_document_types.sql
--
-- Tipos de documento clínicos que el médico genera al terminar la atención.
-- Se añaden a los existentes (prescription, informed_consent, privacy_notice).

INSERT INTO document_types (code, name, number_prefix, requires_patient, position, enabled, created_at, updated_at) VALUES
    ('incapacity',   'Incapacidad',   'INC', 1, 10, 1, datetime('now'), datetime('now')),
    ('recommendations', 'Recomendaciones', 'RMD', 1, 20, 1, datetime('now'), datetime('now'))
ON CONFLICT (code) DO UPDATE SET
    name        = excluded.name,
    number_prefix = excluded.number_prefix,
    requires_patient = excluded.requires_patient,
    position    = excluded.position,
    enabled     = excluded.enabled,
    updated_at  = datetime('now');