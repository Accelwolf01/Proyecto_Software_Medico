# ADR 0026 — Los documentos se emiten contra una versión de plantilla inmutable

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 5

## Contexto

La receta, el consentimiento informado y el aviso de privacidad son documentos
con valor legal. Un documento emitido tiene que poder reproducirse tal como se
entregó, aunque después se corrija una falta de ortografía, se agregue una
cláusula o cambie el formato.

Guardar la plantilla como un texto editable y volver a renderizar el documento
cada vez que se consulta rompe esa garantía: el documento cambiaría por debajo y
nadie podría probar qué decía el original. Tampoco alcanza con guardar el texto
final del documento si se pierde la referencia a la plantilla que lo produjo:
no se podría auditar qué modelo se usó ni comparar emisiones.

Además, el catálogo de documentos no puede estar fijo en el código: un
consultorio agrega una incapacidad, otro una constancia de atención, y eso no
debe exigir una versión nueva del programa.

## Decisión

Los tipos de documento son **filas** (`document_types`), con nombre, código
estable, prefijo del número correlativo, si exigen paciente y si están activos.
El código es inmutable: cambiarlo rompería los documentos ya emitidos, y un
disparador lo impide. Desactivar un tipo no borra nada; solo lo saca de las
listas de emisión.

Cada tipo tiene una plantilla (`document_templates`) y sus versiones
(`document_template_versions`). Publicar una plantilla **agrega** una versión;
nunca edita la anterior. Cada versión guarda el título, el cuerpo, la nota del
cambio, quién la publicó, cuándo y el SHA-256 del cuerpo. La versión vigente es
la de número más alto, y el historial completo queda disponible para consulta.

La tabla de versiones es append-only por disparadores, igual que la bitácora y
los registros clínicos. Publicar exige `documents.manage`; leer exige
`documents.read`.

El documento emitido (T5.4) se congelará contra la versión vigente en ese
momento: guardará el contenido final, la versión, el hash de la plantilla, el
actor y la marca de tiempo. Cambiar la plantilla después no altera lo emitido.

## Alternativas consideradas

- **Una sola plantilla editable por tipo.** Descartada: reescribe la historia.
  Corregir el texto cambiaría también los documentos ya entregados.
- **Guardar solo el texto final del documento, sin versión de plantilla.**
  Descartada: se pierde la trazabilidad entre el modelo y la emisión, y no se
  puede auditar qué plantilla produjo cada documento.
- **Versionar por fecha en lugar de por número.** Descartada: dos publicaciones
  en el mismo segundo son posibles y el orden dejaría de ser determinista. El
  número correlativo por plantilla es explícito y verificable.
- **Renderizar siempre desde la plantilla vigente.** Descartada por la misma
  razón que la primera: el documento cambiaría después de emitido.

## Consecuencias

- El cuerpo de cada versión se guarda completo. Es texto: a la escala de un
  consultorio, el costo es despreciable frente al valor probatorio.
- El hash se calcula sobre el cuerpo exacto que se guarda, de modo que una
  comparación posterior puede detectar una edición por fuera de la aplicación.
- La numeración correlativa de los documentos emitidos (T5.3) se apoyará en el
  prefijo del tipo y en una secuencia por tipo, no en el identificador de fila.
- Cambiar de versión es una decisión explícita y auditada
  (`document.template.publish`), no un efecto secundario de editar un texto.

## Referencias

- `migrations/0017_documents.sql`
- `internal/documents/service.go` (`PublishVersion`, `CurrentVersion`,
  `TemplateHistory`)
- `internal/server/documents.go`
- `web/app.js` (sección Documentos)
- ADR 0002 (SQLite), ADR 0022 (corrección administrativa), ADR 0025 (bitácora
  en transacción)
