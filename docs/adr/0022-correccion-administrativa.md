# ADR 0022 — Corrección de datos administrativos a solicitud del titular

- **Estado:** aceptada
- **Fecha:** 2026-10-18
- **Fase:** 3

## Contexto

La Ley 1581 de 2012 reconoce al titular el derecho a actualizar y rectificar sus
datos personales (art. 8). El proyecto consolidatorio, en su art. 24.3, exige
corregir los datos administrativos **a solicitud del titular** sin tocar los actos
clínicos ya documentados.

Las dos naturalezas de dato ya están separadas en el sistema:

- Los **actos clínicos** son inmutables una vez firmados y su corrección es
  aditiva: una nota aclaratoria que referencia al original por su ID y conserva
  qué decía / qué debía decir / motivo (`T3.4`, `T3.5`). El original nunca se
  reemplaza.
- Los **datos administrativos** de la ficha (nombre, documento, contacto) son
  mutables por diseño, tal como lo decidió el ADR del padrón de pacientes: una
  ficha se edita cuando el dato cambia.

Corregir un dato administrativo no es lo mismo que editarlo por comodidad. Trae
una obligación legal: registrar **quién lo pidió y por qué**. Esa obligación es la
que manda sobre el diseño.

## Decisión

1. **Una capacidad propia: `patients.administrative_correction`.** No se reutiliza
   `patients.update`, porque la operación carga un deber legal de dejar constancia
   de quién la solicitó y con qué motivo, y ese deber no debe quedar pegado a la
   edición administrativa común.
2. **Registro de solo inserción.** Cada solicitud se guarda como una corrección con
   su solicitante, su motivo, su fecha y el detalle de cada dato corregido
   (etiqueta, valor antes y valor después). El registro se escribe contra la
   actualización de la ficha **en la misma transacción**: o quedan los dos, o no
   queda ninguno.
3. **Sin rol nuevo.** Los roles siguen siendo datos (ADR 0017). El dueño del
   consultorio concede la capacidad por rol o por excepción individual; el código
   nunca compara un nombre de rol.
4. **Alcance de escritura acotado.** La operación escribe únicamente en la tabla
   `patients` y en las dos tablas de corrección administrativa. Nunca escribe en
   el registro clínico ni en ninguna otra tabla clínica: corrige la ficha, no el
   acto documentado.

## Consecuencias

- El dueño puede encomendar el deber por separado: la secretaría que ya edita la
  ficha no lo adquiere por eso; hay que concedérselo de forma explícita.
- Toda rectificación queda **respondible ante el titular**: con la fecha, el
  solicitante, el motivo y el antes/después a la vista, el consultorio puede
  contestar qué se cambió y a pedido de quién.
- Corregir un dato al mismo valor que ya tiene se **rechaza** (409): no habría
  cambio que registrar, y una corrección sin cambio es un registro que no dice
  nada.
- La historia clínica no depende de estos cambios: corregir el teléfono o el
  nombre de la ficha deja intactos los actos clínicos y sus aclaraciones.
- La capacidad queda declarada por el módulo de pacientes, así que entra sola en
  el preset del dueño (que toma todas las capacidades registradas) sin tocar
  código de permisos.
