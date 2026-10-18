# ADR 0006 — Unidad de despliegue: un único ejecutable

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El usuario final no es técnico. Cada archivo adicional que tenga que copiar,
mover o configurar es una fuente de error, y la interfaz no puede depender de un
paso de compilación que el consultorio no puede ejecutar.

## Decisión

La unidad de despliegue es **un único `.exe`** (más su instalador). El esquema de
base de datos y el cascarón web viajan **embebidos** dentro del binario.

## Consecuencias

- Las migraciones `*.sql` se embeben con `embed` (`migrations/FS`): no hay
  archivos sueltos que se puedan perder o quedar desincronizados.
- El cascarón web se embebe igual (`web/FS`): sin Node ni paso de compilación.
- Copiar el ejecutable es todo lo necesario para mover la aplicación.
- El instalador de Windows queda para la fase 9 (DA-2).
