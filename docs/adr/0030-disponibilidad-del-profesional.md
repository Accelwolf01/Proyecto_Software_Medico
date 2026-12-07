# ADR 0030 - La agenda se habilita por ventanas concretas antes de agendar

- **Estado:** aceptada
- **Fecha:** 2026-10-20
- **Fase:** 4

## Contexto

El ADR 0023 fijó que una cita es un intervalo explícito y que el conflicto se
detecta dentro de la transacción. Le faltaba una pregunta previa: **cuándo está
el profesional disponible**. Sin esa respuesta el sistema permitía agendar en
cualquier horario, incluso fuera del consultorio o en un día en que el
profesional no atiende.

La agenda real no es una grilla semanal fija: el profesional puede habilitar el
martes de 09:00 a 13:00 y no habilitar el miércoles, o cerrar un bloque cuando
no viene. Por eso la disponibilidad se modela como **ventanas concretas** y no
como una plantilla que se repite sola.

La base es SQLite con un solo escritor (ADR 0002 y 0004), y las citas ya guardan
instantes en UTC normalizados al segundo.

## Decisión

### 1. La agenda se habilita primero; el bloque es la unidad

`availability_blocks` guarda ventanas concretas de un profesional: `starts_at`,
`ends_at`, notas, quién la creó y cuándo. Un bloque es la única fuente de
horarios agendables. **Sin bloque abierto no se puede crear una cita.**

### 2. Una cita debe caber entera en un bloque abierto

`checkAvailability` exige un bloque abierto del profesional que contenga por
completo el intervalo de la cita (`starts_at <= inicio` y `ends_at >= fin`). Se
evalúa tanto al crear como al reprogramar. Una cita que se sale del bloque, o
que cae en un hueco entre bloques, se rechaza con `ErrNoAvailability` (409).

La comprobación corre **dentro de la transacción** que escribe la cita, con la
conexión de la transacción, para que el bloque no pueda cerrarse entre la
verificación y el `INSERT`. Mismo motivo que el chequeo de conflicto del ADR
0023: con `MaxOpenConns(1)`, consultar por fuera de la transacción abierta
bloquea la base.

### 3. Cerrar no borra; y no se cierra un bloque con citas vivas

Cerrar un bloque escribe `cancelled_by` y `cancelled_at` (sellados por el
servidor); la fila queda. Un bloque con citas `scheduled` o `arrived` dentro del
intervalo **no se puede cerrar** (`ErrAvailabilityInUse`): dejaría citas fuera de
la agenda habilitada. Primero se reprograman o se cancelan. Cerrar un bloque ya
cerrado devuelve `ErrAvailabilityClosed`.

Los disparadores de la base rechazan el `DELETE` sobre `availability_blocks` y
la edición de la ventana (`professional_id`, `starts_at`, `ends_at`): una ventana
no se reescribe, se cierra y se abre otra.

### 4. Solo el propio profesional habilita y cierra su agenda

`CreateAvailability` y `CancelAvailability` usan el actor de la sesión como
`professional_id`/dueño del bloque. Cerrar el bloque de otra persona devuelve
`ErrAvailabilityForbidden` (403). Un usuario deshabilitado no puede abrir
disponibilidad nueva (`ErrInvalidAvailability`).

### 5. Los bloques abiertos no se superponen

Dos bloques abiertos del mismo profesional no pueden cruzarse
(`ErrAvailabilityConflict`); dos bloques contiguos (uno termina cuando empieza el
otro) sí se permiten.

### 6. Nueva capacidad, lectura aparte

Se agrega `appointments.availability` para habilitar y cerrar la propia agenda;
el preset `professional` la recibe. Leer los bloques necesita `appointments.read`,
igual que leer la agenda. Esto **refina** el punto 6 del ADR 0023 ("permisos
existentes, sin capacidades nuevas"): la agenda ahora tiene una capacidad propia,
pero no cambia el resto de las decisiones del ADR 0023.

### 7. Auditoría en la misma transacción

Abrir y cerrar un bloque dejan `appointment.availability.create` y
`appointment.availability.cancel` con el actor, el momento del servidor y el
estado antes/después, dentro de la transacción del cambio.

## Alternativas consideradas

- **Plantilla semanal que se repite sola.** Descartada: el profesional no
  atiende todos los días igual, y una plantilla obliga a un concepto de
  excepción que la ventana concreta ya resuelve.
- **Permitir citas fuera de todo bloque.** Descartada: es justamente el error que
  el módulo debe impedir (agendar en un día que no se atiende).
- **Borrar el bloque al cerrarlo.** Descartada: pierde el registro de que hubo
  agenda y de quién la cerró; el patrón del proyecto es no borrar.
- **Editar la ventana en lugar de cerrar y abrir.** Descartada: reescribiría un
  hecho ya usado para agendar; el disparador lo impide.

## Consecuencias

- Agendar exige un paso previo explícito: habilitar la ventana. La interfaz lo
  hace visible ("Habilitar agenda") y el error, cuando falta, es legible.
- Cerrar la agenda es seguro: no deja citas huérfanas fuera de la disponibilidad.
- La disponibilidad queda auditada y reconstruible como la cita.
- El costo de crear/reprogramar una cita es una consulta más, dentro de la misma
  transacción.

## Referencias

- `migrations/0020_availability_blocks.sql`
- `internal/appointments/service.go` (`CreateAvailability`, `CancelAvailability`,
  `Availability`, `checkAvailability`)
- `internal/server/appointments.go` (`/api/appointments/availability`)
- `web/app.js` (`panelDisponibilidad`, `pintarBloque`)
- Hoja de ruta: `odd/tasks/sistema-consultorios-v1.md`, Fase 4
- ADR 0023 (agenda de citas), 0002 (SQLite), 0004 (concurrencia objetivo)
