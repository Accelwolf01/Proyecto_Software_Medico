# ADR 0029 - El aviso de documentos emitidos en una aclaración se calcula al leer

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 5

## Contexto

Una nota aclaratoria corrige el relato de una atención firmada (Resolución 1995,
art. 18). Los documentos emitidos, en cambio, se congelaron antes de la
aclaración y no se reescriben (ADR 0027); cuando el consentimiento se adjuntó a
la atención, el vínculo queda en `record_attachments` (ADR 0028). El profesional
necesita saber que la corrección convive con documentos ya emitidos, para decidir
si corresponde emitir uno nuevo, pero sin dar a entender que el sistema modificó
un documento firmado.

Guardar la lista de documentos afectados al crear la aclaración obligaría a
escribir en el dominio de documentos desde la historia clínica y dejaría el aviso
congelado: un documento adjuntado después también convive con la aclaración.

## Decisión

1. El aviso **no se persiste**: se calcula al leer a partir de los documentos
   emitidos que están adjuntos a la atención corregida.
2. `IssuingService.ForRecords` resuelve varias atenciones en una sola consulta.
   La línea de tiempo del paciente arma el mapa una vez y no consulta por
   aclaración.
3. La respuesta incluye `affected_documents` (id, código y nombre del tipo,
   número y título) en:
   - la creación de la aclaración,
   - la relectura del registro con sus aclaraciones,
   - la línea de tiempo del paciente.
4. El aviso **no amplía permisos**. Sin `documents.read`, la respuesta clínica no
   incluye documentos aunque el usuario pueda leer la historia.
5. La interfaz muestra el aviso dentro de la nota aclaratoria: qué documentos
   involucra y que no cambian; si la corrección modifica sus datos, hay que emitir
   uno nuevo.
6. No hay migración ni cambio de esquema.

## Consecuencias

- La aclaración nunca altera un documento emitido: el aviso es informativo y no
  una constancia de que el documento quedó corregido.
- Un documento adjuntado con posterioridad aparece en el aviso de aclaraciones
  anteriores; es correcto, porque convive con ellas en la misma atención.
- El costo es una consulta acotada al tamaño de la historia; no hay escrituras ni
  eventos de auditoría nuevos (la creación de la aclaración ya se audita).
- Si en el futuro se necesita una constancia de "documento reemitido por esta
  aclaración", será un vínculo explícito entre documentos, no una marca en la
  aclaración.
