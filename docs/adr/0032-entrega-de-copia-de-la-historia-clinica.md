# ADR 0032 - La copia de la historia clínica se entrega como archivo verificable

- **Estado:** aceptada
- **Fecha:** 2026-10-20
- **Fase:** 5

## Contexto

La Ley 1581 de 2012 (art. 24.1) reconoce al titular el derecho a obtener una
copia gratuita de su historia clínica. La copia no es una consulta más: sale del
consultorio, la recibe el titular o su representante y hay que poder probar **qué
se entregó, a quién, cuándo y por quién**. También hay que poder demostrar que el
archivo entregado es exactamente el que se registró, sin depender de que el
paciente lo conserve.

La historia ya está firmada y encadenada (ADR 0010 y 0025), los documentos se
emiten contra versiones inmutables (ADR 0026) y las entregas del aviso de
privacidad dejan constancia (ADR 0031). Faltaba el artefacto de la copia.

## Decisión

### 1. La copia es un ZIP con la historia en PDF y los adjuntos

Cada entrega produce un archivo `historia-clinica.pdf` con portada, antecedentes,
alergias, atenciones y aclaraciones, más los adjuntos en `adjuntos/<id>-<nombre>`.
El PDF se arma con la misma biblioteca Go pura que los documentos (fpdf, cp1252).
Los adjuntos se guardan sin recomprimir (`zip.Store`), porque ya vienen
comprimidos o son imágenes.

Un único archivo simplifica la entrega: se descarga, se imprime o se reenvía sin
perder piezas, y su huella cubre todo el contenido.

### 2. El almacén se direcciona por SHA-256

El ZIP se escribe en un temporal y se renombra a
`<data>/history-copies/<2>/<sha256>.zip`. Dos copias idénticas comparten archivo.
Antes de servir la descarga se recalcula la huella en streaming y se compara con
la registrada: si no coincide, el servicio devuelve `ErrFileMismatch` y no
entrega bytes alterados.

### 3. La constancia guarda dos huellas y la identidad congelada

`history_deliveries` guarda:

- `records_hash`: huella canónica del conjunto de registros clínicos incluidos
  (id, tipo, contenido, firma, cadena y aclaraciones).
- `content_sha256`: huella del ZIP entregado, con su tamaño.
- `patient_name` y `patient_document`: la identidad tal como estaba al entregar.
- `record_count`, `attachment_count`, `scope`, `from_date`, `to_date`,
  `recipient_*`, `medium`, `notes`, `delivered_by` y `delivered_at`.

La constancia es autosuficiente: no se reescribe si después cambia la ficha del
paciente ni si se agregan registros. Los disparadores rechazan `UPDATE` y
`DELETE`; si hubo un error se registra otra entrega.

### 4. Solo se incluyen registros firmados y las aclaraciones viajan con su original

Un borrador no es historia clínica. La copia total incluye todas las atenciones
firmadas y las aclaraciones firmadas; la parcial filtra por fecha de la atención
y **cierra los pares**: si una aclaración cae dentro del período, se incluye su
original aunque esté fuera, y viceversa. Así el período no se lee fuera de
contexto ni se entrega una aclaración huérfana.

Los antecedentes y alergias se incluyen resueltos en la copia total y solo
vigentes en la parcial, que es lo que el período representa.

### 5. Permiso propio para exportar

La entrega exige `clinical.records.export`. La reciben el profesional y el
propietario, no la secretaría: leer la historia (`clinical.records.read`) no
autoriza a sacarla del consultorio. Listar las constancias exige
`clinical.records.read`; descargar el ZIP vuelve a exigir exportación.

### 6. Auditoría en la misma transacción

Registrar la entrega deja `patient.clinical_history.deliver` con el alcance, los
conteos y las huellas, dentro de la transacción del cambio. Descargar el archivo
deja `patient.clinical_history.download` con el identificador de la constancia.

## Alternativas consideradas

- **Generar el PDF al vuelo en cada descarga.** Descartada: el archivo entregado
  debe ser el mismo que se registró. Regenerarlo en cada descarga abre la puerta
  a que una biblioteca o una plantilla distinta produzca otros bytes.
- **Guardar solo la huella y el PDF, sin el ZIP.** Descartada: los adjuntos son
  parte de la historia y perderlos obliga a un segundo mecanismo de entrega.
- **Incluir borradores para no perder nada.** Descartada: un borrador no está
  firmado y no es historia clínica; entregarlo como tal confunde al receptor.
- **Un permiso compartido con la emisión de documentos.** Descartada: exportar la
  historia completa es una capacidad distinta y más sensible que emitir una
  receta.

## Consecuencias

- La copia es verificable por dos huellas y no depende de la ficha actual.
- El almacén deduplica copias idénticas y crece con el contenido, no con la
  cantidad de entregas.
- La secretaría no puede exportar la historia; si el flujo real lo exige, se
  revisa con una decisión explícita.
- T5.9 (acceso de familiares y causahabientes) reutiliza la misma constancia y el
  mismo permiso; solo cambia quién puede pedirla y con qué soporte.

## Referencias

- `migrations/0022_history_deliveries.sql`
- `internal/historycopy/service.go`, `internal/historycopy/pdf.go`
- `internal/server/history_deliveries.go`
- `web/app.js` (`seccionCopiaHistoria`)
- Hoja de ruta: `odd/tasks/sistema-consultorios-v1.md`, Fase 5, T5.8
- ADR 0010 (historia firmada), 0025 (auditoría en transacción), 0031 (entrega
  del aviso de privacidad)
