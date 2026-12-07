# ADR 0018 — Modo simple por defecto, lo avanzado a un clic

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El sistema es, por debajo, complejo: permisos, excepciones, auditoría y
trazabilidad. Pero el usuario final no tiene capacitación y no debe enfrentarse a
esa complejidad para hacer su trabajo diario.

## Decisión

**Modo simple por defecto, lo avanzado a un clic.** Toda capacidad avanzada vive
detrás de un enlace explícito; el camino por defecto nunca obliga a entenderla.
Ninguna tarea de administración debe requerir más de tres pasos.

## Consecuencias

- La maquinaria de permisos, auditoría y trazabilidad es **invisible** para el
  usuario final.
- El administrador parte de plantillas y no ve la matriz de permisos salvo que
  la pida (nuevo enlace "Avanzado").
- Si un flujo necesita más de tres pasos, el flujo está mal diseñado: se corrige
  el flujo, no se le pide más al usuario.
