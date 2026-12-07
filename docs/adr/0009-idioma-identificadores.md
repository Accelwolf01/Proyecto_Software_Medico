# ADR 0009 — Idioma de los identificadores de código: inglés

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El código usa bibliotecas de terceros y convenciones universales. Los
identificadores en español mezclados con API en inglés generan traducciones
inconsistentes y problemas de codificación.

## Decisión

Todos los **identificadores de código** (paquetes, tipos, funciones, variables,
columnas, nombres de archivo de código) se escriben en **inglés**.

## Consecuencias

- El código se lee de forma uniforme y encaja con las bibliotecas que usa.
- Se evitan problemas de codificación por caracteres no ASCII en identificadores.
- Los textos que ve el usuario van en español (ADR 0007) y los comentarios
  también (ADR 0010): la separación es deliberada.
