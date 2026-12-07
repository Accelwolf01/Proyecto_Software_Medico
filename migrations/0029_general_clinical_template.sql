-- 0029_general_clinical_template.sql
--
-- Completa la plantilla general de historia clínica. La versión original traía
-- cuatro secciones (motivo, hallazgos, diagnóstico, plan), suficientes para
-- empezar pero cortas frente a lo que la Resolución 1995/1999 espera de una
-- atención: además del motivo, hacen falta la enfermedad actual, los
-- antecedentes, el examen físico con signos vitales y las recomendaciones.
--
-- La migración es conservadora a propósito: solo reemplaza las plantillas que
-- siguen teniendo exactamente el juego original. Si un consultorio ya editó su
-- plantilla, su trabajo se respeta: nadie pierde secciones ajustadas a mano.
--
-- Las plantillas viven en datos; esta migración no cambia código, solo completa
-- el punto de partida. Las secciones nuevas aparecen en las especialidades que
-- copiaron la plantilla general, porque son las que faltan.

-- Las plantillas intactas se juntan antes de tocar nada: después del DELETE la
-- condición original ya no se podría evaluar.
CREATE TEMP TABLE plantillas_intactas AS
SELECT t.id AS id
FROM encounter_templates t
WHERE (SELECT COUNT(*) FROM encounter_template_fields f WHERE f.template_id = t.id) = 4
  AND (SELECT COUNT(*) FROM encounter_template_fields f
       WHERE f.template_id = t.id
         AND f.key IN ('motivo_consulta', 'hallazgos', 'diagnostico', 'plan')) = 4;

DELETE FROM encounter_template_fields WHERE template_id IN (SELECT id FROM plantillas_intactas);

INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
SELECT intactas.id, seccion.key, seccion.label, seccion.field_type, seccion.options, seccion.position, seccion.required
FROM plantillas_intactas intactas
JOIN (
    SELECT 'motivo_consulta' AS key, 'Motivo de consulta' AS label, 'textarea' AS field_type, '[]' AS options, 0 AS position, 1 AS required
    UNION ALL SELECT 'enfermedad_actual', 'Enfermedad actual', 'textarea', '[]', 1, 0
    UNION ALL SELECT 'antecedentes', 'Antecedentes', 'textarea', '[]', 2, 0
    UNION ALL SELECT 'presion_arterial', 'Presión arterial', 'text', '[]', 3, 0
    UNION ALL SELECT 'temperatura', 'Temperatura (°C)', 'number', '[]', 4, 0
    UNION ALL SELECT 'peso_kg', 'Peso (kg)', 'number', '[]', 5, 0
    UNION ALL SELECT 'talla_cm', 'Talla (cm)', 'number', '[]', 6, 0
    UNION ALL SELECT 'examen_fisico', 'Examen físico', 'textarea', '[]', 7, 0
    UNION ALL SELECT 'diagnostico', 'Diagnóstico', 'textarea', '[]', 8, 0
    UNION ALL SELECT 'plan', 'Plan', 'textarea', '[]', 9, 0
    UNION ALL SELECT 'recomendaciones', 'Recomendaciones', 'textarea', '[]', 10, 0
) AS seccion ON 1 = 1
ORDER BY seccion.position;

DROP TABLE plantillas_intactas;
