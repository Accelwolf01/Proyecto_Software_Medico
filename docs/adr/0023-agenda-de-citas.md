# ADR 0023 — Agenda de citas

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 4

## Contexto

La agenda es el primer módulo que registra **lo que todavía no pasó** y, al
mismo tiempo, una parte del relato asistencial: quién tenía turno, quién lo
canceló, cuándo y por qué. La hoja de ruta exige (`T4.1`–`T4.6`):

- detectar conflictos de horario;
- que cancelar sea un **evento, no un borrado**, con actor, marca de tiempo del
  servidor y motivo obligatorio;
- que el motivo salga de una **lista cerrada** (con texto libre opcional), para
  poder contarlo y reportarlo;
- la misma estructura para reprogramación e inasistencia;
- vistas de día, semana y por profesional;
- registrar la llegada y enlazarla con la atención que produjo.

La base es SQLite con un solo escritor (`MaxOpenConns(1)`, ADR 0002 y 0004), y
la interfaz no tiene paso de compilación: HTML, CSS y JavaScript servidos y
empaquetados en el mismo binario.

## Decisión

### 1. La cita no se borra; su historia es una secuencia de eventos

`appointments` guarda el estado actual y `appointment_events` guarda lo que
ocurrió. Cancelar, reprogramar, marcar inasistencia, registrar la llegada y
cerrar contra una atención **agregan** una fila al historial; ninguna borra ni
reescribe la anterior. Un disparador rechaza el `DELETE` sobre `appointments`,
igual que en la historia clínica y en la bitácora.

`appointments.status` es una **caché** del último evento, mantenida en la misma
transacción. Sirve para consultar la agenda sin leer todo el historial; la
fuente de verdad sigue siendo `appointment_events`.

### 2. Motivos de lista cerrada, guardados como datos

`appointment_reasons` es un catálogo por filas (`cancel`, `no_show`,
`reschedule`) con un código estable. El código `otro` exige texto libre. La
lista es la que hace contable el motivo; el texto libre acompaña, no reemplaza.
El servicio valida que el motivo pertenezca al tipo de evento: cancelar no
acepta un motivo de inasistencia.

### 3. Intervalo explícito, sin zona horaria del consultorio

Cada cita guarda `starts_at` y `ends_at` en UTC, normalizados al segundo y con
ancho fijo (RFC3339). El agendamiento recibe un **desde y hasta explícitos**; la
interfaz calcula los límites del día o de la semana en la zona del equipo. La
agenda no depende de una configuración de zona horaria del servidor.

La hora la fija quien agenda, no el reloj del servidor: se permite cargar citas
pasadas para reconstruir la agenda. Las marcas de creación y de cada evento sí
las sella el servidor.

### 4. El conflicto se detecta dentro de la transacción

El solapamiento se evalúa contra las citas **vivas** del mismo profesional
(`scheduled` y `arrived`), con `starts_at < fin` y `ends_at > inicio`. La
comprobación corre dentro de la transacción de alta o reprogramación, con la
conexión de la transacción.

Esto último no es un detalle: con `MaxOpenConns(1)`, consultar por el grupo de
conexiones con una transacción abierta **bloquea para siempre**. La prueba de
mutación que movió el chequeo fuera de la transacción colgó el proceso. La
regresión queda cubierta por `TestConcurrentCreatesCannotDoubleBook`: cuatro
altas simultáneas al mismo horario, exactamente una gana.

### 5. Llegada y enlace con la atención

`arrive` marca la llegada. `link-encounter` exige que la cita esté en `arrived`,
que la atención pertenezca al **mismo paciente** y que la cita no esté enlazada;
después la cierra en `completed`. El enlace se hace con una actualización
condicional, de modo que dos enlaces simultáneos no pueden cerrar la misma cita
dos veces. La atención puede existir antes de la cita: el enlace reconoce ese
caso, que es el habitual cuando la atención se registra primero.

### 6. Permisos existentes, sin capacidades nuevas

Se usan `appointments.read` y `appointments.manage`, ya declarados con el módulo
y la pestaña "Agenda". Leer la historia de una cita no exige el permiso de
administración de usuarios: el nombre del actor se resuelve por JOIN al leer.

## Alternativas consideradas

- **Borrar la cita al cancelar.** Descartada: pierde el relato y contradice el
  criterio de la fase. El costo de conservarla es una fila y un estado.
- **Motivo como texto libre.** Descartada: no se puede contar ni reportar, que
  es justamente lo que la hoja de ruta pide.
- **Estado derivado siempre de los eventos.** Descartada por costo de lectura:
  cada consulta de agenda tendría que agregar el historial completo. La caché
  mantenida en la misma transacción conserva la velocidad sin cambiar la fuente
  de verdad.
- **Bloquear el horario con un índice único.** Descartada: el solapamiento no es
  igualdad. Un índice único sobre el inicio no impide 09:00–10:00 y 09:30–10:30.
- **Guardar la hora local del consultorio.** Descartada: obliga a una
  configuración global y a decidir qué pasa cuando cambia. Los límites locales
  los calcula la interfaz y la base guarda instantes.

## Consecuencias

- La agenda se puede auditar y reconstruir: cada cambio tiene actor, momento y
  motivo.
- El estado actual y el historial pueden divergir solo por una edición externa;
  la verificación de integridad de la fase 3 no cubre estas tablas, pero el
  disparador impide el borrado y la aplicación siempre escribe ambos en la misma
  transacción.
- La lista de motivos es configurable por filas; agregar uno no requiere tocar
  código.
- El costo de leer la historia de una cita es una consulta con JOIN a `users`,
  acotada por el índice de `appointment_id`.

## Referencias

- `migrations/0016_appointments.sql`
- `internal/appointments/service.go`
- `internal/server/appointments.go`
- `web/app.js` (`pintarAgenda`)
- Hoja de ruta: `odd/tasks/sistema-consultorios-v1.md`, Fase 4
- ADR 0002 (SQLite), 0004 (concurrencia objetivo), 0013 (modelo de permisos)
