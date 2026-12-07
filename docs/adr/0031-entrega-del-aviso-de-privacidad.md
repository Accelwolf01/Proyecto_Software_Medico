# ADR 0031 - El aviso de privacidad se entrega con constancia de la versión

- **Estado:** aceptada
- **Fecha:** 2026-10-20
- **Fase:** 5

## Contexto

La Ley 1581 de 2012 (art. 12) obliga a informar al titular sobre el tratamiento
de sus datos mediante un aviso de privacidad. No basta con tener el texto: hay
que poder probar **qué versión se entregó, a quién, cuándo, por quién y por qué
medio**.

El sistema ya tiene las piezas del texto: el tipo `privacy_notice` (AVP) existe
desde la migración 0017 y sus plantillas se publican por versiones inmutables
(ADR 0026). Lo que faltaba era la **constancia de entrega**. La secretaría es
quien recibe al paciente y ya captura la autorización de tratamiento de datos,
pero no tiene `documents.issue`, que es la capacidad de emitir documentos.

## Decisión

### 1. La constancia congela la versión entregada

`privacy_notice_deliveries` guarda la versión vigente del aviso en el momento de
la entrega: `template_version_id`, `template_version`, `title`, `body` y
`body_hash`. La constancia es autosuficiente: se puede leer y imprimir sin
depender de que la plantilla siga vigente, y una versión posterior no la altera.

La versión se lee **dentro de la misma transacción** que inserta la constancia.
Sin una versión publicada no hay qué entregar y el servicio devuelve
`ErrPrivacyNoticeNotPublished` (409).

### 2. La fila es append-only

Los disparadores rechazan `UPDATE` y `DELETE`. Una entrega no se corrige ni se
borra: si hubo un error, se registra otra entrega y la anterior queda a la vista.
Es el mismo patrón de las autorizaciones y de los documentos emitidos.

### 3. El momento y el medio los fija el servidor

`delivered_at` lo sella el servidor en UTC; el cliente no aporta un "ahora". El
medio (`papel`, `digital_firmado`, `en_pantalla`) y la calidad de quien recibe
(`titular`, `representante`) forman parte de la prueba y se validan contra un
conjunto cerrado.

### 4. Capacidad propia para entregar

Se agrega `documents.deliver` para registrar la entrega. La reciben los presets
`professional` y `secretary`, porque la entrega ocurre en la recepción del
paciente. Leer las constancias exige `documents.read`. Esto separa "entregar el
aviso" de "emitir documentos": la secretaría no necesita `documents.issue`.

### 5. Desactivar el tipo no borra la obligación

La entrega no exige que el tipo esté activo; solo exige una versión publicada.
Desactivar la emisión del AVP no elimina el deber de entregarlo.

### 6. Auditoría en la misma transacción

Registrar la entrega deja `patient.privacy_notice.deliver` con el actor, el
momento del servidor, la versión, la huella del cuerpo y el medio, dentro de la
transacción del cambio.

## Alternativas consideradas

- **Emitir el AVP con el motor de emisión y referenciar `issued_document_id`.**
  Descartada para la v1: obliga a un paso previo de emisión y a darle
  `documents.issue` a la secretaría, que solo necesita entregar. La constancia
  con la versión congelada ya es el artefacto probatorio. Si más adelante se
  exige un PDF numerado y firmado, se puede emitir el AVP y referenciarlo sin
  cambiar el modelo de constancia.
- **Guardar solo `template_version_id` y leer el cuerpo por join.** Descartada:
  la constancia debe poder imprimirse y verificarse sin depender de otra tabla, y
  el cuerpo es la prueba de lo que el titular recibió.
- **Permitir editar la constancia para corregir un error.** Descartada: reescribe
  un hecho ya entregado. Se registra otra entrega.

## Consecuencias

- La constancia es autosuficiente y verificable por su huella.
- Cada entrega duplica el cuerpo del aviso (unos pocos KB); es el costo de que la
  prueba no dependa de la plantilla.
- La secretaría puede cumplir el art. 12 en el mismo momento en que recibe al
  paciente, sin permisos de emisión.
- T5.8 (copia de la historia clínica) seguirá su propio camino: su artefacto no
  es una plantilla versionada, sino una exportación de registros.

## Referencias

- `migrations/0021_privacy_notice_deliveries.sql`
- `internal/documents/deliveries.go` (`DeliveryService`)
- `internal/server/privacy_notice_deliveries.go`
- `web/app.js` (`seccionAvisoPrivacidad`)
- Hoja de ruta: `odd/tasks/sistema-consultorios-v1.md`, Fase 5, T5.7
- ADR 0026 (documentos versionados), 0017 (autorizaciones de datos)
