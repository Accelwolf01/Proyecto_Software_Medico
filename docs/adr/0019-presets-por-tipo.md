# ADR 0019 — Presets por tipo de consultorio

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0 (se implementa en la fase 9)

## Contexto

En el primer arranque el consultorio tiene que quedar operativo sin configurar
nada. Pero un consultorio odontológico y uno médico no necesitan los mismos
roles, ni las mismas pantallas, ni la misma estructura de atención.

## Decisión

El asistente de primer arranque crea los **roles estándar según el perfil del
consultorio**: odontológico, médico o mixto.

## Consecuencias

- El consultorio parte de una plantilla coherente con su tipo, no de una matriz
  vacía (ver ADR 0018).
- La especialidad se activa como dato por instalación (`T2.4`); el odontograma se
  oculta por completo cuando la odontología está desactivada (`T6.4`).
- Estos presets son datos, no código: agregar un perfil nuevo no debería exigir
  una versión nueva del producto.
