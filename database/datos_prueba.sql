-- ============================================================================
-- ClinDesk - Datos de prueba y catalogos semilla
-- ----------------------------------------------------------------------------
-- Carga los catalogos del sistema y un conjunto de datos de demostracion:
-- 3 cuentas, 2 especialidades, 5 pacientes y 2 historias clinicas firmadas.
--
-- Uso (despues de database/esquema.sql sobre una base vacia):
--   sqlite3 consultorios.db < database/datos_prueba.sql
--
-- ADVERTENCIA: las cuentas incluidas son de DEMOSTRACION y sus contrasenas
-- estan documentadas abajo. No usar este archivo en una instalacion real.
--   admin      / ClinDesk-Demo-2026   (superadministrador)
--   doctor     / 12345678             (rol Medico)
--   secretaria / 12345678             (rol Secretaria)
--
-- No se incluyen: audit_log (bitacora de ejecucion), sessions (sesiones vivas)
-- ni system_config (contiene la clave de maquina, secreto por instalacion).
-- ============================================================================

PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;

-- roles: 2 fila(s)
INSERT INTO "roles" ("id", "name", "description", "is_system", "disabled_at", "created_at", "updated_at") VALUES (1, 'Médico', 'Atiende pacientes y escribe la historia clínica.', 0, NULL, '2026-12-11T13:01:01.5574648Z', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "roles" ("id", "name", "description", "is_system", "disabled_at", "created_at", "updated_at") VALUES (2, 'Secretaría', 'Registra pacientes y administra la agenda, sin acceso a la historia clínica.', 0, NULL, '2026-12-11T13:01:01.5585013Z', '2026-12-11T13:01:01.5585013Z');

-- role_permissions: 27 fila(s)
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'appointments.availability', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'appointments.manage', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'appointments.read', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'clinical.records.correct', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'clinical.records.export', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'clinical.records.read', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'clinical.records.sign', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'clinical.records.write', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'documents.deliver', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'documents.issue', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'documents.read', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'patients.data_authorization', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'patients.deceased', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'patients.read', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'patients.third_party', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'patients.update', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (1, 'reports.read', '2026-12-11T13:01:01.5574648Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'appointments.manage', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'appointments.read', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'documents.deliver', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'documents.read', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.create', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.data_authorization', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.import', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.read', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.third_party', '2026-12-11T13:01:01.5585013Z');
INSERT INTO "role_permissions" ("role_id", "permission", "created_at") VALUES (2, 'patients.update', '2026-12-11T13:01:01.5585013Z');

-- specialties: 2 fila(s)
INSERT INTO "specialties" ("code", "label", "enabled", "updated_at") VALUES ('medicine', 'Medicina general', 1, '2026-12-11T13:01:01.5558867Z');
INSERT INTO "specialties" ("code", "label", "enabled", "updated_at") VALUES ('dentistry', 'Odontología', 1, '2026-12-11T13:01:01.5564323Z');

-- users: 3 fila(s)
INSERT INTO "users" ("id", "username", "full_name", "role_id", "is_superadmin", "document_type", "document_number", "password_hash", "disabled_at", "created_at", "updated_at", "pin_hash") VALUES (1, 'admin', 'Leidy Liliana Jimenez Leon', NULL, 1, NULL, NULL, '$argon2id$v=19$m=65536,t=1,p=4$yGqRsAu285hyLTxXNQnA8A$c/1OQcqpITCtiAnSAYFwrRmRJ33PNg/d3d5YreNfwPI', NULL, '2026-12-11T13:01:01.5543041Z', '2026-12-11T13:01:01.5543041Z', NULL);
INSERT INTO "users" ("id", "username", "full_name", "role_id", "is_superadmin", "document_type", "document_number", "password_hash", "disabled_at", "created_at", "updated_at", "pin_hash") VALUES (2, 'doctor', 'Doctor Genérico', 1, 0, NULL, NULL, '$argon2id$v=19$m=65536,t=1,p=4$IAB+sCfv+Q7j1Vt8qilfIA$jhLtLJ54qv9XCGg1Cwy5hMuGAnle0Y4l3Ok05+vwgzc', NULL, '2026-12-11T13:01:01.5790967Z', '2026-12-11T13:01:01.5790967Z', NULL);
INSERT INTO "users" ("id", "username", "full_name", "role_id", "is_superadmin", "document_type", "document_number", "password_hash", "disabled_at", "created_at", "updated_at", "pin_hash") VALUES (3, 'secretaria', 'Secretaría Genérica', 2, 0, NULL, NULL, '$argon2id$v=19$m=65536,t=1,p=4$o84YGTxdopUoW+ECbWUH5w$/7AKR0wmBBm8kvySPMhdslE2sEr1YuOzWJbgw33ZGFM', NULL, '2026-12-11T13:01:01.5951227Z', '2026-12-11T13:01:01.5951227Z', NULL);

-- user_specialties: 1 fila(s)
INSERT INTO "user_specialties" ("user_id", "specialty_code", "created_at") VALUES (2, 'medicine', '2026-12-11T13:01:01.5971301Z');

-- document_types: 5 fila(s)
INSERT INTO "document_types" ("id", "code", "name", "number_prefix", "requires_patient", "position", "enabled", "created_at", "updated_at") VALUES (1, 'prescription', 'Receta médica', 'REC', 1, 0, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z');
INSERT INTO "document_types" ("id", "code", "name", "number_prefix", "requires_patient", "position", "enabled", "created_at", "updated_at") VALUES (2, 'informed_consent', 'Consentimiento informado', 'CON', 1, 1, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z');
INSERT INTO "document_types" ("id", "code", "name", "number_prefix", "requires_patient", "position", "enabled", "created_at", "updated_at") VALUES (3, 'privacy_notice', 'Aviso de privacidad', 'AVP', 1, 2, 1, '2026-10-19T00:00:00Z', '2026-10-19T00:00:00Z');
INSERT INTO "document_types" ("id", "code", "name", "number_prefix", "requires_patient", "position", "enabled", "created_at", "updated_at") VALUES (4, 'incapacity', 'Incapacidad', 'INC', 1, 10, 1, '2026-12-11 13:01:01', '2026-12-11 13:01:01');
INSERT INTO "document_types" ("id", "code", "name", "number_prefix", "requires_patient", "position", "enabled", "created_at", "updated_at") VALUES (5, 'recommendations', 'Recomendaciones', 'RMD', 1, 20, 1, '2026-12-11 13:01:01', '2026-12-11 13:01:01');

-- document_templates: 3 fila(s)
INSERT INTO "document_templates" ("id", "type_code", "name", "created_at", "updated_at") VALUES (1, 'prescription', 'Receta médica', '2026-12-11T13:01:01.5981287Z', '2026-12-11T13:01:01.5981287Z');
INSERT INTO "document_templates" ("id", "type_code", "name", "created_at", "updated_at") VALUES (2, 'incapacity', 'Incapacidad', '2026-12-11T13:01:01.599129Z', '2026-12-11T13:01:01.599129Z');
INSERT INTO "document_templates" ("id", "type_code", "name", "created_at", "updated_at") VALUES (3, 'recommendations', 'Recomendaciones', '2026-12-11T13:01:01.599129Z', '2026-12-11T13:01:01.599129Z');

-- document_template_versions: 3 fila(s)
INSERT INTO "document_template_versions" ("id", "template_id", "version", "title", "body", "body_hash", "change_note", "published_by", "published_at") VALUES (1, 1, 1, 'Receta médica v1', 'RECETA MÉDICA

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Medicamentos:
{{medicamentos}}

Firma: {{profesional}}', 'da597f0e5f4dd416f7adffb19bf458d83985c53223ece312a5e9b42b0527dac4', 'Versión inicial', 2, '2026-12-11T13:01:01.5981287Z');
INSERT INTO "document_template_versions" ("id", "template_id", "version", "title", "body", "body_hash", "change_note", "published_by", "published_at") VALUES (2, 2, 1, 'Incapacidad v1', 'CERTIFICADO DE INCAPACIDAD

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Se certifica que el paciente presenta incapacidad laboral por {{dias}} día(s).

Motivo: {{motivo}}
Diagnóstico: {{diagnostico}}
Observaciones: {{observaciones}}

Firma: {{profesional}}', '30c0a29b4af0b9196512cb9c409db6406b61fa9d4b5c7efcb0fb18d0bad9f24e', 'Versión inicial', 2, '2026-12-11T13:01:01.599129Z');
INSERT INTO "document_template_versions" ("id", "template_id", "version", "title", "body", "body_hash", "change_note", "published_by", "published_at") VALUES (3, 3, 1, 'Recomendaciones v1', 'RECOMENDACIONES MÉDICAS

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Diagnóstico: {{diagnostico}}

Recomendaciones:
{{recomendaciones}}

Firma: {{profesional}}', '8c90b6c48c0c923d16df1e4e9b734458d965100892755e0be5b8ec60f2e4d1c8', 'Versión inicial', 2, '2026-12-11T13:01:01.599129Z');

-- appointment_reasons: 10 fila(s)
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (1, 'paciente_no_puede', 'cancel', 'El paciente no puede asistir', 0, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (2, 'profesional_no_disponible', 'cancel', 'El profesional no está disponible', 1, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (3, 'error_de_agenda', 'cancel', 'Error de agenda', 2, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (4, 'otro', 'cancel', 'Otro motivo', 3, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (5, 'no_asistio', 'no_show', 'No asistió sin aviso', 0, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (6, 'aviso_tardio', 'no_show', 'Avisó después del horario', 1, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (7, 'otro', 'no_show', 'Otro motivo', 2, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (8, 'solicitud_del_paciente', 'reschedule', 'Solicitud del paciente', 0, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (9, 'cambio_del_profesional', 'reschedule', 'Cambio del profesional', 1, 1);
INSERT INTO "appointment_reasons" ("id", "code", "kind", "label", "position", "active") VALUES (10, 'otro', 'reschedule', 'Otro motivo', 2, 1);

-- dental_procedure: 8 fila(s)
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (1, 'filling', 'Restauración (empaste)', 'Restauración directa con composite/amalgama', '["occlusal", "mesial", "distal", "facial", "lingual"]', 0, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (2, 'crown', 'Corona', 'Corona total (metal-cerámica, zirconia, etc.)', '["occlusal", "mesial", "distal", "facial", "lingual"]', 1, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (3, 'endodontics', 'Endodoncia', 'Tratamiento de conductos (uni/bimultirradicular)', '[]', 2, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (4, 'extraction', 'Exodoncia', 'Extracción simple o quirúrgica', '[]', 3, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (5, 'sealant', 'Sellante de fosas y fisuras', 'Sellante preventivo en superficie oclusal', '["occlusal"]', 4, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (6, 'prophylaxis', 'Profilaxis (limpieza)', 'Limpieza dental profesional', '[]', 5, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (7, 'fluoride', 'Aplicación de flúor', 'Barniz/gel de flúor tópico', '[]', 6, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');
INSERT INTO "dental_procedure" ("id", "code", "label", "description", "applicable_surfaces", "position", "enabled", "created_at", "updated_at") VALUES (8, 'splint', 'Férula/aponador', 'Férula de descarga o aparato ortopédico', '[]', 7, 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');

-- tooth_surface: 5 fila(s)
INSERT INTO "tooth_surface" ("key", "label") VALUES ('occlusal', 'Oclusal / Incisal');
INSERT INTO "tooth_surface" ("key", "label") VALUES ('mesial', 'Mesial');
INSERT INTO "tooth_surface" ("key", "label") VALUES ('distal', 'Distal');
INSERT INTO "tooth_surface" ("key", "label") VALUES ('facial', 'Facial / Bucal');
INSERT INTO "tooth_surface" ("key", "label") VALUES ('lingual', 'Lingual / Palatinal');

-- dental_procedure_template: 1 fila(s)
INSERT INTO "dental_procedure_template" ("id", "specialty_code", "name", "enabled", "created_at", "updated_at") VALUES (1, 'dentistry', 'Odontología general', 1, '2026-10-21T00:00:00Z', '2026-10-21T00:00:00Z');

-- dental_procedure_template_item: 8 fila(s)
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (1, 1, 'filling', 0, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (2, 1, 'crown', 1, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (3, 1, 'endodontics', 2, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (4, 1, 'extraction', 3, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (5, 1, 'sealant', 4, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (6, 1, 'prophylaxis', 5, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (7, 1, 'fluoride', 6, 0, 1);
INSERT INTO "dental_procedure_template_item" ("id", "template_id", "procedure_code", "position", "required", "enabled") VALUES (8, 1, 'splint', 7, 0, 1);

-- encounter_templates: 2 fila(s)
INSERT INTO "encounter_templates" ("id", "specialty_code", "name", "enabled", "created_at", "updated_at") VALUES (1, 'medicine', 'Medicina general', 1, '2026-10-18T00:00:00Z', '2026-10-18T00:00:00Z');
INSERT INTO "encounter_templates" ("id", "specialty_code", "name", "enabled", "created_at", "updated_at") VALUES (2, 'dentistry', 'Odontología', 1, '2026-10-18T00:00:00Z', '2026-10-18T00:00:00Z');

-- encounter_template_fields: 22 fila(s)
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (9, 2, 'motivo_consulta', 'Motivo de consulta', 'textarea', '[]', 0, 1);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (10, 1, 'motivo_consulta', 'Motivo de consulta', 'textarea', '[]', 0, 1);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (11, 2, 'enfermedad_actual', 'Enfermedad actual', 'textarea', '[]', 1, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (12, 1, 'enfermedad_actual', 'Enfermedad actual', 'textarea', '[]', 1, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (13, 2, 'antecedentes', 'Antecedentes', 'textarea', '[]', 2, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (14, 1, 'antecedentes', 'Antecedentes', 'textarea', '[]', 2, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (15, 2, 'presion_arterial', 'Presión arterial', 'text', '[]', 3, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (16, 1, 'presion_arterial', 'Presión arterial', 'text', '[]', 3, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (17, 2, 'temperatura', 'Temperatura (°C)', 'number', '[]', 4, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (18, 1, 'temperatura', 'Temperatura (°C)', 'number', '[]', 4, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (19, 2, 'peso_kg', 'Peso (kg)', 'number', '[]', 5, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (20, 1, 'peso_kg', 'Peso (kg)', 'number', '[]', 5, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (21, 2, 'talla_cm', 'Talla (cm)', 'number', '[]', 6, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (22, 1, 'talla_cm', 'Talla (cm)', 'number', '[]', 6, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (23, 2, 'examen_fisico', 'Examen físico', 'textarea', '[]', 7, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (24, 1, 'examen_fisico', 'Examen físico', 'textarea', '[]', 7, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (25, 2, 'diagnostico', 'Diagnóstico', 'textarea', '[]', 8, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (26, 1, 'diagnostico', 'Diagnóstico', 'textarea', '[]', 8, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (27, 2, 'plan', 'Plan', 'textarea', '[]', 9, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (28, 1, 'plan', 'Plan', 'textarea', '[]', 9, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (29, 2, 'recomendaciones', 'Recomendaciones', 'textarea', '[]', 10, 0);
INSERT INTO "encounter_template_fields" ("id", "template_id", "key", "label", "field_type", "options", "position", "required") VALUES (30, 1, 'recomendaciones', 'Recomendaciones', 'textarea', '[]', 10, 0);

-- patients: 5 fila(s)
INSERT INTO "patients" ("id", "full_name", "document_type", "document_number", "birth_date", "phone", "address", "email", "emergency_contact_name", "emergency_contact_phone", "field_values", "disabled_at", "created_at", "updated_at", "deceased_at", "deceased_reason", "deceased_recorded_by", "deceased_recorded_at") VALUES (1, 'María Fernanda Gómez', 'DEMO', 'DEMO-0001', '1991-03-14', '300 555 0101', 'Calle 45 # 12-30, Bogotá', 'maria.gomez@example.com', '', '', '{}', NULL, '2026-12-11T13:01:01.6001293Z', '2026-12-11T13:01:01.6001293Z', NULL, '', NULL, NULL);
INSERT INTO "patients" ("id", "full_name", "document_type", "document_number", "birth_date", "phone", "address", "email", "emergency_contact_name", "emergency_contact_phone", "field_values", "disabled_at", "created_at", "updated_at", "deceased_at", "deceased_reason", "deceased_recorded_by", "deceased_recorded_at") VALUES (2, 'Jorge Iván Ramírez', 'DEMO', 'DEMO-0002', '1967-08-02', '310 555 0102', 'Carrera 68 # 22-14, Medellín', 'jorge.ramirez@example.com', '', '', '{}', NULL, '2026-12-11T13:01:01.6011296Z', '2026-12-11T13:01:01.6011296Z', NULL, '', NULL, NULL);
INSERT INTO "patients" ("id", "full_name", "document_type", "document_number", "birth_date", "phone", "address", "email", "emergency_contact_name", "emergency_contact_phone", "field_values", "disabled_at", "created_at", "updated_at", "deceased_at", "deceased_reason", "deceased_recorded_by", "deceased_recorded_at") VALUES (3, 'Luisa Fernanda Torres', 'DEMO', 'DEMO-0003', '1998-11-27', '320 555 0103', 'Avenida 30 # 5-60, Cali', 'luisa.torres@example.com', '', '', '{}', NULL, '2026-12-11T13:01:01.6016351Z', '2026-12-11T13:01:01.6016351Z', NULL, '', NULL, NULL);
INSERT INTO "patients" ("id", "full_name", "document_type", "document_number", "birth_date", "phone", "address", "email", "emergency_contact_name", "emergency_contact_phone", "field_values", "disabled_at", "created_at", "updated_at", "deceased_at", "deceased_reason", "deceased_recorded_by", "deceased_recorded_at") VALUES (4, 'Carlos Andrés Mejía', 'DEMO', 'DEMO-0004', '1980-05-09', '315 555 0104', 'Calle 100 # 15-25, Bogotá', 'carlos.mejia@example.com', '', '', '{}', NULL, '2026-12-11T13:01:01.6036434Z', '2026-12-11T13:01:01.6036434Z', NULL, '', NULL, NULL);
INSERT INTO "patients" ("id", "full_name", "document_type", "document_number", "birth_date", "phone", "address", "email", "emergency_contact_name", "emergency_contact_phone", "field_values", "disabled_at", "created_at", "updated_at", "deceased_at", "deceased_reason", "deceased_recorded_by", "deceased_recorded_at") VALUES (5, 'Ana María Cárdenas', 'DEMO', 'DEMO-0005', '1963-12-01', '318 555 0105', 'Carrera 43 # 18-70, Barranquilla', 'ana.cardenas@example.com', '', '', '{}', NULL, '2026-12-11T13:01:01.6036434Z', '2026-12-11T13:01:01.6036434Z', NULL, '', NULL, NULL);

-- clinical_records: 2 fila(s)
INSERT INTO "clinical_records" ("id", "patient_id", "kind", "professional_id", "content", "corrects_record_id", "previous_text", "corrected_text", "reason", "created_by", "created_at", "updated_at", "signed_by", "signed_at", "chain_seq", "prev_hash", "entry_hash", "archived_at", "archived_by", "archive_reason") VALUES (1, 1, 'encounter', 1, 'Motivo de consulta: cefalea de tres días de evolución.
Enfermedad actual: refiere cefalea holocraneana, sorda, de intensidad moderada, que aumenta al final de la jornada y mejora con el descanso. Niega fiebre, náuseas, vómito, déficit motor o alteración visual.
Antecedentes: migraña ocasional en la adolescencia. Sin hipertensión ni diabetes conocidas. No consume alcohol ni tabaco.
Presión arterial: 118/76 mmHg
Temperatura: 36.6 °C
Peso: 62 kg
Talla: 164 cm
Examen físico: paciente alerta, orientada, afebril. Cuello sin rigidez. Examen neurológico sin déficit. Piel y mucosas normales.
Diagnóstico: cefalea tensional. Se descartan signos de alarma.
Plan: analgesia con acetaminofén 500 mg cada 8 horas por tres días. Hidratación y pausas activas. Control si persiste o aparecen signos de alarma.
Recomendaciones: acudir a urgencias si presenta fiebre, vómito en proyectil, déficit de fuerza, alteración del habla o cefalea súbita e intensa.', NULL, '', '', '', 1, '2026-12-11T13:06:53.2161087Z', '2026-12-11T13:06:53.218668Z', 1, '2026-12-11T13:06:53.218668Z', 1, '', '5a305e916d10058ade776ace0165e275f7e6c00356dfcf7ef82edae78883e811', NULL, NULL, '');
INSERT INTO "clinical_records" ("id", "patient_id", "kind", "professional_id", "content", "corrects_record_id", "previous_text", "corrected_text", "reason", "created_by", "created_at", "updated_at", "signed_by", "signed_at", "chain_seq", "prev_hash", "entry_hash", "archived_at", "archived_by", "archive_reason") VALUES (2, 2, 'encounter', 1, 'Motivo de consulta: control de diabetes mellitus tipo 2 y ajuste del tratamiento.
Enfermedad actual: refiere adherencia irregular a metformina 850 mg dos veces al día y glucometrías capilares sin registro. Niega hipoglucemias sintomáticas, visión borrosa o dolor en los pies. Refiere astenia leve de dos semanas.
Antecedentes: diabetes mellitus tipo 2 diagnosticada hace doce años. Hipertensión arterial en tratamiento con enalapril 10 mg diarios. Madre con diabetes.
Presión arterial: 138/86 mmHg
Temperatura: 36.3 °C
Peso: 76 kg
Talla: 158 cm
Examen físico: paciente alerta, afebril, hidratada. Piel sin lesiones. Pulsos pedios presentes y simétricos. Sensibilidad conservada al monofilamento en ambos pies. Sin úlceras ni micosis interdigital.
Diagnóstico: diabetes mellitus tipo 2 con control irregular. Hipertensión arterial esencial.
Plan: reforzar adherencia a metformina 850 mg cada 12 horas. Solicitar hemoglobina glicosilada, glucemia en ayunas, creatinina y perfil lipídico. Control en un mes con resultados.
Recomendaciones: registrar la glucemia capilar dos veces por semana, mantener dieta baja en azúcares libres, caminar 30 minutos diarios y revisar los pies a diario. Consultar de inmediato ante cualquier herida que no cicatriza.', NULL, '', '', '', 1, '2026-12-11T13:06:53.2205638Z', '2026-12-11T13:06:53.2226666Z', 1, '2026-12-11T13:06:53.2226666Z', 2, '', '503163599ba0e39caa4d56f119896e9c236003add5e7082e2591cb382fd2c7d4', NULL, NULL, '');

COMMIT;
PRAGMA foreign_keys = ON;
