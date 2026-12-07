# ADR 0027 — El documento emitido se congela y el PDF se genera con una biblioteca Go pura

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 5

## Contexto

La ADR 0026 dejó las plantillas versionadas y adelantó la emisión: el documento
emitido debía congelarse contra la versión vigente. Faltaba decidir cómo se
produce el PDF, cómo se numera cada documento y dónde vive el archivo una vez
emitido.

El PDF tiene que generarse en el servidor, sin depender de un navegador ni de
herramientas externas instaladas en la máquina del consultorio. El producto se
distribuye como un único binario que compila para Windows y Linux
(`CGO_ENABLED=0`, ADR 0006), así que una biblioteca que exija cgo o un motor
externo rompería esa promesa.

## Decisión

### Emisión y congelamiento

Emitir es una operación transaccional (`internal/documents/issue.go`):

1. Se lee, dentro de la transacción, el tipo y la **versión vigente** de la
   plantilla.
2. Se calcula la secuencia con `MAX(sequence) + 1` por tipo y se arma el número
   `<prefijo>-<seis dígitos>` (por ejemplo `REC-000001`). La secuencia no usa el
   identificador de fila: un número no se reutiliza ni depende del orden de
   inserción global.
3. Se resuelven los marcadores `{{clave}}` con los datos del paciente, la fecha,
   el número, el emisor y el tipo, más los valores que aporta el cliente. Un
   marcador sin valor, o con formato inválido, aborta la emisión sin dejar fila.
4. Se guarda el **texto ya resuelto**, junto con el nombre y el documento del
   paciente congelados, la versión de plantilla, el hash del cuerpo de esa
   versión y una huella canónica del documento (`content_hash`).
5. Se genera el PDF, se guarda en disco y recién entonces se inserta la fila y
   se confirma. Si falla cualquier paso no queda documento emitido.

La tabla `issued_documents` es append-only por disparadores, como la bitácora y
los registros clínicos: un documento emitido no se edita ni se borra.

### Renderizador

El PDF se genera con **`github.com/go-pdf/fpdf`** (v0.9.0, licencia MIT) detrás
de la interfaz `Renderer`. La elección se verificó antes de escribir código:

- no importa cgo (`CGO_ENABLED=0` compila para Windows y `linux/amd64`);
- el binario de prueba creció unos 4,4 MB;
- sus fuentes base cubren el español con `UnicodeTranslatorFromDescriptor`
  (cp1252), suficiente para los documentos del consultorio.

El renderizador es un detalle: la interfaz permite reemplazarlo sin tocar la
emisión ni el almacenamiento.

### Almacenamiento y verificación

El PDF se guarda direccionado por contenido en
`<datos>/documents/<dos primeros del sha>/<sha>.pdf`, con escritura atómica y
deduplicación por contenido, igual que los adjuntos clínicos. Al descargar, el
servidor vuelve a calcular el SHA-256 del archivo y lo compara con la huella
guardada: si no coincide, responde error en lugar de entregar un documento
alterado.

Leer documentos exige `documents.read`; emitir, `documents.issue`. Descargar el
PDF de un paciente deja un evento `patient.read` en la bitácora.

## Alternativas consideradas

- **Generar el PDF en el navegador.** Descartada: el servidor no podría probar
  qué archivo entregó, y el documento dependería del navegador y de su versión.
- **Un motor externo (wkhtmltopdf, Chromium, LaTeX).** Descartada: agrega una
  dependencia pesada y específica de la plataforma, y rompe el despliegue de un
  solo binario.
- **Renderizar de nuevo la plantilla al descargar.** Descartada en la ADR 0026:
  el documento cambiaría después de emitido.
- **Guardar el PDF en la base.** Descartada: infla la base viva y complica el
  respaldo; el archivo direccionado por contenido ya es verificable y
  deduplicable.

## Consecuencias

- El cuerpo resuelto se guarda completo. Es texto y el costo es despreciable
  frente al valor probatorio.
- La huella del PDF y la huella del contenido permiten distinguir una edición
  externa del archivo de un cambio en la plantilla.
- Cambiar de versión de plantilla no altera ningún documento ya emitido; las
  emisiones nuevas usan la versión vigente en ese momento.
- La numeración es por tipo. Dos tipos distintos pueden compartir el mismo
  número de secuencia porque el prefijo los distingue.

## Referencias

- `migrations/0018_issued_documents.sql`
- `internal/documents/issue.go` (`Issue`, `PDF`, `resolveBody`, `contentHash`)
- `internal/documents/pdf.go` (`FPDFRenderer`)
- `internal/server/issued_documents.go`
- `web/app.js` (emisión y documentos emitidos)
- ADR 0006 (compilación cruzada), ADR 0026 (plantillas versionadas)
