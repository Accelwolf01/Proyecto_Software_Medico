# ADR 0002 — Almacenamiento: SQLite embebido

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El consultorio no tiene un administrador de bases de datos ni quien lo
mantenga. El volumen de información de un consultorio pequeño es modesto y las
escrituras son esporádicas.

## Decisión

Usar **SQLite** embebido, con un driver **puro en Go** (`modernc.org/sqlite`),
no con CGO.

## Consecuencias

- No hay proceso de base de datos que administrar: la base es un archivo.
- Al ser un driver puro en Go, `CGO_ENABLED=0` funciona y la compilación cruzada
  a Linux sigue siendo trivial, sin compilador de C.
- La configuración de durabilidad (WAL y sincronización) es responsabilidad
  nuestra y está implementada en `internal/store` (ver ADR 0003 y T0.11).
- Limitación conocida: un solo escritor. Es aceptable para el objetivo de
  concurrencia (ADR 0004).
- El cifrado en reposo queda abierto en DA-1; SQLCipher exigiría CGO y se
  revisaría solo si un requisito duro lo obliga.
