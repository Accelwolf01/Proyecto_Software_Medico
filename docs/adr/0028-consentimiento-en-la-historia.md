# ADR 0028 — El consentimiento emitido se adjunta a la atención dentro de la historia

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 5

## Contexto

La emisión de documentos (ADR 0027) deja un PDF congelado en el almacén de
documentos. El consentimiento informado, además de ser un documento emitido, es
parte de la historia clínica: la Resolución 1995 de Colombia lo trata como un
anexo del acto clínico. La historia ya tiene adjuntos inmutables por atención
(`record_attachments`), pero nada los vinculaba con un documento emitido por el
sistema. Subirlo a mano obligaría a descargar el PDF y volver a cargarlo, con la
posibilidad de adjuntar otra versión o el archivo equivocado.

## Decisión

Emitir un documento acepta una **atención opcional** (`record_id`):

1. La atención manda sobre el paciente. Si se indican ambos, se verifica que
   coincidan; si no, la emisión se rechaza. Si solo se indica la atención, el
   paciente se hereda de ella.
2. El documento y su adjunto se escriben en **la misma transacción**. Si falla el
   adjunto, no queda documento emitido sin copia en la historia.
3. El PDF se copia al almacén de adjuntos, direccionado por su SHA-256. La
   historia conserva así su propia evidencia, aunque el módulo de documentos
   cambie. El costo es una segunda copia del mismo archivo (unos pocos KiB).
4. `record_attachments.issued_document_id` deja el vínculo explícito con el
   documento emitido. Un índice único parcial impide adjuntar dos veces el mismo
   documento.
5. La emisión depende de un puerto (`documents.RecordAttacher`) que implementa la
   historia clínica; el dominio de documentos no conoce su almacenamiento.
6. La interfaz ofrece las atenciones del paciente al emitir y avisa que el PDF
   quedará adjunto. Sin atención elegida, el documento se emite igual.

## Consecuencias

- Un consentimiento emitido aparece en la historia de la atención como un
  adjunto más, descargable por la misma ruta que los archivos subidos a mano.
- Los adjuntos siguen siendo inmutables y deduplicados por contenido dentro de su
  almacén.
- La cadena de auditoría registra `document.issue` y `record.attachment.add` en
  la misma transacción.
- Emitir documentos sin atención sigue siendo válido: no todo documento nace de
  una consulta.
- Las bases anteriores reciben la columna nueva con la migración 0019; los
  adjuntos viejos quedan con `issued_document_id` nulo.
